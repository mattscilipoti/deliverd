// Road distance from OpenStreetMap: Nominatim geocoding (ZIPs come first from zcta.go) and OSRM driving routes behind the Travel
// and Explainer interfaces, with a disk cache (.geo.json), request spacing and 429 back-off.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Road miles to an origin come from OpenStreetMap data: Nominatim turns a place
// into a point, and OSRM drives between two points. Both are free public
// services with a policy of about one request a second, a real User-Agent and
// light use, so every answer is cached on disk and requests are spaced out.

const (
	defaultNominatimURL = "https://nominatim.openstreetmap.org"
	defaultOSRMURL      = "https://routing.openstreetmap.de/routed-car"
	geoUserAgent        = "picr/0.1 (personal route-ranking tool; github.com/mattscilipoti/deliverd)"
	geoFile             = ".geo.json"
	metersPerMile       = 1609.344
)

// Place is where someone is, as text. A ZIP, a city, or both: the smaller of the
// two areas is used, so a ZIP wins in a big city and a city in a big rural ZIP.
type Place struct {
	Street string // a street address ("123 Main St"), which with the city and ZIP is the most exact
	City   string
	Zip    string
	// Coord says Lat and Lon are the place: a GPS fix, such as the phone's. It is exact, so nothing is looked up
	// for it and the street, city and ZIP are not used.
	Coord    bool
	Lat, Lon float64
}

func (p Place) Empty() bool {
	return !p.Coord && strings.TrimSpace(p.Street) == "" && strings.TrimSpace(p.City) == "" && strings.TrimSpace(p.Zip) == ""
}

// String is the place as shown: "Glen Burnie, MD 21061", with the street first when there is one
// ("123 Main St, Glen Burnie, MD 21061"), so a drive is looked up again when the address is added or changed.
func (p Place) String() string {
	if p.Coord {
		return fmt.Sprintf("%.5f,%.5f", p.Lat, p.Lon)
	}
	base := strings.TrimSpace(strings.TrimSpace(p.City) + " " + strings.TrimSpace(p.Zip))
	if s := strings.TrimSpace(p.Street); s != "" {
		return s + ", " + base
	}
	return base
}

// Where a Point came from. The first two need no network.
const (
	srcCensus = "Census" // the embedded ZIP table
	srcCache  = "cache"  // an earlier lookup, saved in .geo.json
	srcOSM    = "OSM"    // Nominatim, just now
	srcGPS    = "GPS"    // a fix given as coordinates (the phone's): nothing was looked up
)

// Local reports a point found without the network.
func (p Point) Local() bool {
	return p.Source == srcCensus || p.Source == srcCache || p.Source == srcGPS
}

// SourceLabel says where the point came from and whether the network was used.
func (p Point) SourceLabel() string {
	switch {
	case p.Source == "":
		return ""
	case p.Local():
		return "offline: " + p.Source
	}
	return "network: " + p.Source
}

// Point is a spot on the map; Area is the size, in square degrees, of the box
// the geocoder gave for it (a small box means a precise spot).
type Point struct {
	Lat, Lon, Area float64
	Label          string `json:"label,omitempty"` // what the map calls the place it found: "975, Waterview Drive, Sunrise Beach, ..."
	Rank           int    `json:"rank,omitempty"`  // the map's place_rank: 30 is a building or house number, lower is a street or an area
	Source         string `json:"-"`               // where it came from: srcCensus, srcCache or srcOSM
}

// Leg is one drive: road miles and time.
type Leg struct {
	Miles float64
	Time  time.Duration
}

// Travel works out the drive from one place to another.
type Travel interface {
	Drive(ctx context.Context, from, to Place) (Leg, error)
}

// Geo is Travel over Nominatim and OSRM, with a disk cache.
type Geo struct {
	Client       *http.Client
	NominatimURL string
	OSRMURL      string
	Path         string        // the cache file, or "" for none
	Gap          time.Duration // the least time between two requests

	Now func() time.Time // the clock; tests replace it

	mu      sync.Mutex
	last    time.Time
	blocked map[string]time.Time // host: no requests until then, after a 429
	strikes map[string]int       // host: refusals in a row, for the backoff
	loaded  bool
	Points  map[string]Point `json:"points"`
	Legs    map[string]Leg   `json:"legs"`
	Venues  map[string]Venue `json:"venues"`
	Uses    map[string]useStat

	Pins    []string        // the home's texts: entries mentioning one are never dropped (HomePins)
	memLegs map[string]Leg  // drives with a coordinate at an end: this session only, never saved
	misses  map[string]miss // places the map could not find, for GeoMissFor
}

func NewGeo(dir string) *Geo {
	g := &Geo{
		Client:       &http.Client{Timeout: 15 * time.Second},
		NominatimURL: defaultNominatimURL,
		OSRMURL:      defaultOSRMURL,
		Gap:          1100 * time.Millisecond,
	}
	if dir != "" {
		g.Path = filepath.Join(dir, geoFile)
	}
	return g
}

func (g *Geo) load() {
	if g.loaded {
		return
	}
	g.loaded = true
	g.Points, g.Legs, g.Venues, g.Uses = map[string]Point{}, map[string]Leg{}, map[string]Venue{}, map[string]useStat{}
	if g.Path == "" {
		return
	}
	data, err := os.ReadFile(g.Path)
	if err != nil {
		return
	}
	var disk struct {
		Points map[string]Point   `json:"points"`
		Legs   map[string]Leg     `json:"legs"`
		Venues map[string]Venue   `json:"venues"`
		Uses   map[string]useStat `json:"uses"`
	}
	if json.Unmarshal(data, &disk) == nil {
		defer g.prune() // forget what has not been used for long enough
		if disk.Venues != nil {
			g.Venues = disk.Venues
		}
		if disk.Points != nil {
			g.Points = disk.Points
		}
		if disk.Legs != nil {
			g.Legs = disk.Legs
		}
		if disk.Uses != nil {
			g.Uses = disk.Uses
		}
	}
}

func (g *Geo) save() {
	if g.Path == "" {
		return
	}
	data, err := json.Marshal(struct {
		Points map[string]Point   `json:"points"`
		Legs   map[string]Leg     `json:"legs"`
		Venues map[string]Venue   `json:"venues"`
		Uses   map[string]useStat `json:"uses"`
	}{g.Points, g.Legs, g.Venues, g.Uses})
	if err != nil || os.MkdirAll(filepath.Dir(g.Path), 0o755) != nil {
		return
	}
	tmp := g.Path + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil {
		os.Rename(tmp, g.Path)
	}
}

// RateLimitedError says a service told us to slow down (or to go away) and when
// we may ask again. While it holds, no request is sent to that service.
type RateLimitedError struct {
	Host  string
	Until time.Time
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("%s asked us to slow down; trying again at %s", e.Host, e.Until.Format("15:04:05"))
}

const (
	backoffFirst = time.Minute
	backoffMax   = 15 * time.Minute
)

func (g *Geo) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

// retryAfter reads a Retry-After header, which is seconds or an HTTP date; 0 if absent or bad.
func (g *Geo) retryAfter(h string) time.Duration {
	h = strings.TrimSpace(h)
	if secs, err := strconv.Atoi(h); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(h); err == nil {
		return t.Sub(g.now())
	}
	return 0
}

// refused records that host refused us. It waits as long as Retry-After says, or else
// a minute that doubles with each refusal in a row, never more than backoffMax.
func (g *Geo) refused(host, retryAfter string) *RateLimitedError {
	if g.blocked == nil {
		g.blocked, g.strikes = map[string]time.Time{}, map[string]int{}
	}
	g.strikes[host]++
	wait := g.retryAfter(retryAfter)
	if wait <= 0 {
		wait = backoffFirst << (g.strikes[host] - 1)
	}
	wait = min(wait, backoffMax)
	until := g.now().Add(wait)
	g.blocked[host] = until
	return &RateLimitedError{Host: host, Until: until}
}

// get fetches a URL as JSON, waiting out the gap since the last request. A service that
// has refused us is left alone until its wait is over.
func (g *Geo) get(ctx context.Context, u string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	host := req.URL.Host
	if until, ok := g.blocked[host]; ok && g.now().Before(until) {
		return &RateLimitedError{Host: host, Until: until}
	}
	if wait := g.Gap - time.Since(g.last); wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	g.last = time.Now()
	req.Header.Set("User-Agent", geoUserAgent)
	resp, err := g.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		delete(g.strikes, host)
		delete(g.blocked, host)
	case http.StatusTooManyRequests, http.StatusForbidden, http.StatusServiceUnavailable:
		// 429 is the polite refusal; Nominatim answers 403 to a client it has blocked,
		// and a busy server says 503. All three mean back off.
		return g.refused(host, resp.Header.Get("Retry-After"))
	default:
		return fmt.Errorf("%s answered %s", host, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(into)
}

// locate geocodes one text (an address, a city or a ZIP) to a point. A ZIP comes from the embedded Census
// table when it is there, else is looked up as a postal code; a city is free text. Both are US only.
func (g *Geo) locate(ctx context.Context, kind, text string) (Point, error) {
	if kind == "zip" {
		if p, ok := zctaPoint(text); ok {
			return p, nil // the Census table knows its true area, which Nominatim's box doesn't
		}
	}
	key := kind + ":" + strings.ToLower(text)
	if p, ok := g.Points[key]; ok {
		g.touch(usePoint, key)
		p.Source = srcCache
		return p, nil
	}
	if err := g.knownMiss(key); err != nil {
		return Point{}, err // asked a moment ago and the map did not have it
	}
	q := url.Values{"format": {"jsonv2"}, "limit": {"1"}, "countrycodes": {"us"}}
	if kind == "zip" {
		q.Set("postalcode", text)
	} else {
		q.Set("q", text)
	}
	var found []struct {
		Lat  string   `json:"lat"`
		Lon  string   `json:"lon"`
		Box  []string `json:"boundingbox"` // south, north, west, east
		Name string   `json:"display_name"`
		Rank int      `json:"place_rank"`
	}
	if err := g.get(ctx, g.NominatimURL+"/search?"+q.Encode(), &found); err != nil {
		return Point{}, err
	}
	if len(found) == 0 {
		err := errNotFound(text)
		g.rememberMiss(key, err)
		return Point{}, err
	}
	lat, err1 := strconv.ParseFloat(found[0].Lat, 64)
	lon, err2 := strconv.ParseFloat(found[0].Lon, 64)
	if err1 != nil || err2 != nil {
		return Point{}, fmt.Errorf("bad position for %q", text)
	}
	p := Point{Lat: lat, Lon: lon, Area: math.Inf(1), Label: found[0].Name, Rank: found[0].Rank}
	if len(found[0].Box) == 4 {
		var b [4]float64
		ok := true
		for i, s := range found[0].Box {
			var err error
			if b[i], err = strconv.ParseFloat(s, 64); err != nil {
				ok = false
			}
		}
		if ok {
			p.Area = (b[1] - b[0]) * (b[3] - b[2]) * math.Cos(lat*math.Pi/180)
		}
	}
	if math.IsInf(p.Area, 1) {
		p.Area = 1e9 // JSON can't hold +Inf; an unknown box is "big"
	}
	g.Points[key] = p
	g.touch(usePoint, key)
	p.Source = srcOSM
	return p, nil
}

// Candidate is one lookup made for a place: its address, its ZIP or its city.
type Candidate struct {
	Kind  string // "Address", "ZIP" or "City"
	Text  string
	Point Point
	Err   error
}

// Resolution is what was found for a place, and which candidate is used (-1 if none).
type Resolution struct {
	Candidates []Candidate
	Used       int
}

// SqMiles is the size of the box the geocoder gave, roughly.
func (p Point) SqMiles() float64 { return p.Area * degMiles * degMiles }

// Explainer shows how a place was looked up; Geo is one.
type Explainer interface {
	Explain(ctx context.Context, pl Place) Resolution
}

// Explain looks up a place's ZIP and city and says which is used.
func (g *Geo) Explain(ctx context.Context, pl Place) Resolution {
	g.mu.Lock()
	defer g.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, travelTimeout)
	defer cancel()
	g.load()
	res := g.resolve(ctx, pl)
	g.save()
	return res
}

// resolve looks up the address, the ZIP and the city of a place; the smallest area is used.
func (g *Geo) resolve(ctx context.Context, pl Place) Resolution {
	res := Resolution{Used: -1}
	if pl.Coord { // a fix is the place: no lookup, and the smallest area there is
		res.Candidates = []Candidate{{Kind: "GPS", Text: pl.String(), Point: Point{Lat: pl.Lat, Lon: pl.Lon, Area: 1e-12, Source: srcGPS}}}
		res.Used = 0
		return res
	}
	for _, c := range []struct{ kind, text string }{{"Address", ""}, {"ZIP", strings.TrimSpace(pl.Zip)}, {"City", strings.TrimSpace(pl.City)}} {
		var p Point
		var err error
		if c.kind == "Address" {
			if strings.TrimSpace(pl.Street) == "" {
				continue
			}
			c.text, p, err = g.locateAddress(ctx, pl)
		} else {
			if c.text == "" {
				continue
			}
			p, err = g.locate(ctx, strings.ToLower(c.kind), c.text)
		}
		res.Candidates = append(res.Candidates, Candidate{Kind: c.kind, Text: c.text, Point: p, Err: err})
		if err == nil && (res.Used < 0 || p.Area < res.Candidates[res.Used].Point.Area) {
			res.Used = len(res.Candidates) - 1
		}
	}
	return res
}

// addressQueries are the texts an address is tried as, most exact first: with the city and ZIP, then with the
// state and ZIP alone. The second is for the mailing city that the map does not use for that street (a
// "Crownsville" address that OpenStreetMap files under another locality); the ZIP still pins it down.
func addressQueries(pl Place) []string {
	street, city, zip := strings.TrimSpace(pl.Street), strings.TrimSpace(pl.City), strings.TrimSpace(pl.Zip)
	join := func(parts ...string) string {
		var keep []string
		for _, p := range parts {
			if p != "" {
				keep = append(keep, p)
			}
		}
		return strings.Join(keep, ", ")
	}
	qs := []string{join(street, strings.TrimSpace(city+" "+zip))}
	if _, state := splitState(city); state != "" && zip != "" {
		qs = append(qs, join(street, state+" "+zip))
	}
	return qs
}

// locateAddress finds an address, trying addressQueries in turn; it returns the text that found it, or the
// first text and the error if none did.
func (g *Geo) locateAddress(ctx context.Context, pl Place) (text string, p Point, err error) {
	qs := addressQueries(pl)
	for i, q := range qs {
		pt, e := g.locate(ctx, "address", q)
		if e == nil {
			return q, pt, nil
		}
		if i == 0 {
			text, err = q, e
		}
		if errors.As(e, new(*RateLimitedError)) || errors.Is(e, context.DeadlineExceeded) {
			break // not "not found": the next text would be refused too
		}
	}
	return text, Point{}, err
}

// point is the point resolve used, or the first error.
func (r Resolution) point() (Point, error) {
	if r.Used >= 0 {
		return r.Candidates[r.Used].Point, nil
	}
	for _, c := range r.Candidates {
		if c.Err != nil {
			return Point{}, c.Err
		}
	}
	return Point{}, errors.New("no place given")
}

// Drive is the road distance and time from one place to another.
func (g *Geo) Drive(ctx context.Context, from, to Place) (Leg, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, travelTimeout) // from when it has its turn, not from when it asked
	defer cancel()
	g.load()
	key := strings.ToLower(from.String() + " > " + to.String())
	legs, saved := g.legsFor(from, to)
	if l, ok := legs[key]; ok {
		if saved {
			g.touch(useLeg, key)
		}
		return l, nil
	}
	a, err := g.resolve(ctx, from).point()
	if err != nil {
		return Leg{}, err
	}
	b, err := g.resolve(ctx, to).point()
	if err != nil {
		return Leg{}, err
	}
	u := fmt.Sprintf("%s/route/v1/driving/%.5f,%.5f;%.5f,%.5f?overview=false", g.OSRMURL, a.Lon, a.Lat, b.Lon, b.Lat)
	var res struct {
		Code   string `json:"code"`
		Routes []struct {
			Distance float64 `json:"distance"` // meters
			Duration float64 `json:"duration"` // seconds
		} `json:"routes"`
	}
	if err := g.get(ctx, u, &res); err != nil {
		g.save() // keep the places found so far
		return Leg{}, err
	}
	if res.Code != "Ok" || len(res.Routes) == 0 {
		g.save()
		return Leg{}, fmt.Errorf("no road route from %s to %s", from, to)
	}
	leg := Leg{
		Miles: math.Round(res.Routes[0].Distance/metersPerMile*10) / 10,
		Time:  time.Duration(math.Round(res.Routes[0].Duration/60)) * time.Minute,
	}
	legs[key] = leg
	if saved {
		g.touch(useLeg, key)
		g.save()
	}
	return leg, nil
}
