// Finding a vendor's shop in a city (Nominatim place search) and driving to it, behind the
// VendorTravel interface. The first match is used; a pick of 1, 2, ... asks for the next match,
// for when the first is the wrong branch. Every search is cached, a miss too.

package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrNoVenue says the map has no (further) match for a vendor in a city.
var ErrNoVenue = errors.New("no such place on the map")

// maxVendorPicks is the most matches asked for when looking for another location.
const maxVendorPicks = 5

// Venue is where a search put a vendor: a point and, when the map gave one, a street address.
// Found is false for a search that came back without that match, so it is not asked again.
type Venue struct {
	Found    bool
	Lat, Lon float64
	Address  string
}

// VendorTravel drives to a vendor's shop in a city. Geo is one; a Travel that is not skips vendors.
type VendorTravel interface {
	DriveToVendor(ctx context.Context, from Place, vendor, city string, pick int) (Leg, string, error)
}

func venueKey(vendor, city string, pick int) string {
	return strings.ToLower(vendor + " | " + city + " | " + strconv.Itoa(pick))
}

// venue finds match number pick of vendor in city, from the cache or Nominatim.
func (g *Geo) venue(ctx context.Context, vendor, city string, pick int) (Venue, error) {
	key := venueKey(vendor, city, pick)
	v, ok := g.Venues[key]
	if ok {
		g.touch(useVenue, key)
	}
	if !ok {
		q := url.Values{"format": {"jsonv2"}, "limit": {strconv.Itoa(min(pick+1, maxVendorPicks))}, "countrycodes": {"us"},
			"addressdetails": {"1"}, "q": {vendor + ", " + city}}
		var found []struct {
			Lat     string            `json:"lat"`
			Lon     string            `json:"lon"`
			Display string            `json:"display_name"`
			Address map[string]string `json:"address"`
		}
		if err := g.get(ctx, g.NominatimURL+"/search?"+q.Encode(), &found); err != nil {
			return Venue{}, err
		}
		for i := 0; i <= pick && i < maxVendorPicks; i++ {
			var one Venue
			if i < len(found) {
				lat, err1 := strconv.ParseFloat(found[i].Lat, 64)
				lon, err2 := strconv.ParseFloat(found[i].Lon, 64)
				if err1 == nil && err2 == nil {
					one = Venue{Found: true, Lat: lat, Lon: lon, Address: streetAddress(found[i].Address, found[i].Display)}
				}
			}
			g.Venues[venueKey(vendor, city, i)] = one
			g.touch(useVenue, venueKey(vendor, city, i))
		}
		v = g.Venues[key]
	}
	if !v.Found {
		return Venue{}, fmt.Errorf("%w: %s in %s", ErrNoVenue, vendor, city)
	}
	return v, nil
}

// streetAddress is "7800 Ritchie Highway" from a Nominatim address: the street without the city,
// which the route already names. With no street it is the first part of the long display name.
func streetAddress(a map[string]string, display string) string {
	if street := strings.TrimSpace(a["house_number"] + " " + a["road"]); street != "" {
		return street
	}
	first, _, _ := strings.Cut(display, ",")
	return strings.TrimSpace(first)
}

// DriveToVendor is the road distance and time from a place to match number pick of a vendor in a
// city, with the street address found. ErrNoVenue (wrapped) means the map has no such match.
func (g *Geo) DriveToVendor(ctx context.Context, from Place, vendor, city string, pick int) (Leg, string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, travelTimeout)
	defer cancel()
	g.load()
	defer g.save()
	key := strings.ToLower(from.String() + " > " + venueKey(vendor, city, pick))
	v, err := g.venue(ctx, vendor, city, pick)
	if err != nil {
		return Leg{}, "", err
	}
	legs, saved := g.legsFor(from, Place{})
	if l, ok := legs[key]; ok {
		if saved {
			g.touch(useLeg, key)
		}
		return l, v.Address, nil
	}
	a, err := g.resolve(ctx, from).point()
	if err != nil {
		return Leg{}, "", err
	}
	u := fmt.Sprintf("%s/route/v1/driving/%.5f,%.5f;%.5f,%.5f?overview=false", g.OSRMURL, a.Lon, a.Lat, v.Lon, v.Lat)
	var res struct {
		Code   string `json:"code"`
		Routes []struct {
			Distance float64 `json:"distance"`
			Duration float64 `json:"duration"`
		} `json:"routes"`
	}
	if err := g.get(ctx, u, &res); err != nil {
		return Leg{}, "", err
	}
	if res.Code != "Ok" || len(res.Routes) == 0 {
		return Leg{}, "", fmt.Errorf("no road route from %s to %s", from, vendor)
	}
	leg := Leg{
		Miles: math.Round(res.Routes[0].Distance/metersPerMile*10) / 10,
		Time:  time.Duration(math.Round(res.Routes[0].Duration/60)) * time.Minute,
	}
	legs[key] = leg
	if saved {
		g.touch(useLeg, key)
	}
	return leg, v.Address, nil
}
