// Gig records: when a route is marked Accepted, picr appends a record of that gig to an exchange file,
// one JSON object per line, for triplog to import (picr is the first half of a local-first sync; triplog
// merges by id, highest HLC wins). Offered and Denied bids never make a record. Un-accepting, or deleting
// or cutting an accepted route, appends a tombstone (deleted:true) for the same id; accepting again
// appends deleted:false with a newer HLC; editing an accepted route appends the new values; a line is
// never written when nothing in the record changed.
//
// The record's numbers and where they come from: pay_cents is Route.Pay (USD) rounded to whole cents;
// miles, deliveries, origin, destination, carrier, vendor and notes are the route's own fields as typed;
// accepted_at is Route.BidAcceptedAt in UTC; id is Route.ID (a random v4 UUID); hlc comes from the clock
// in hlcclock.go. A route without a carrier is skipped, because triplog needs the carrier to decide which
// session the gig belongs to.

package main

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// GigSource is the "source" of every record this program writes.
const GigSource = "picr"

// GigRecord is one line of the exchange file. The field order is the file's.
type GigRecord struct {
	ID          string  `json:"id"`
	HLC         string  `json:"hlc"`
	Deleted     bool    `json:"deleted"`
	AcceptedAt  string  `json:"accepted_at"` // UTC RFC 3339, from Route.BidAcceptedAt
	Carrier     string  `json:"carrier"`
	Vendor      string  `json:"vendor"`
	PayCents    int64   `json:"pay_cents"` // Route.Pay in USD, rounded to whole cents
	Miles       float64 `json:"miles"`     // Route.Miles
	Deliveries  int     `json:"deliveries"`
	Origin      string  `json:"origin"`
	Destination string  `json:"destination"`
	Notes       string  `json:"notes"`
	Source      string  `json:"source"`
}

// sameContent is true when two records say the same thing, whatever their clocks.
func (r GigRecord) sameContent(o GigRecord) bool {
	r.HLC, o.HLC = "", ""
	return r == o
}

// newUUID is a random version 4 UUID.
func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // the system has no randomness: nothing sensible can go on
	}
	b[6] = b[6]&0x0f | 0x40 // version 4
	b[8] = b[8]&0x3f | 0x80 // variant 10
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// GigRecordFor is the record for an accepted route (without its hlc).
func GigRecordFor(r Route) GigRecord {
	return GigRecord{
		ID:          r.ID,
		AcceptedAt:  r.BidAcceptedAt.UTC().Format(time.RFC3339),
		Carrier:     r.Carrier,
		Vendor:      r.Vendor,
		PayCents:    int64(math.Round(r.Pay * 100)),
		Miles:       r.Miles,
		Deliveries:  r.Deliveries,
		Origin:      r.Origin,
		Destination: r.Destination,
		Notes:       r.Notes,
		Source:      GigSource,
	}
}

// What Sync did for a route.
type GigAction int

const (
	GigNone      GigAction = iota // nothing to write: not accepted, or nothing changed
	GigRecorded                   // an accepted gig, new to the file or accepted again
	GigUpdated                    // an accepted gig whose values changed
	GigRetracted                  // a tombstone
	GigSkipped                    // accepted but cannot be recorded (see the reason)
)

// GigResult is what Sync did and, when it did not write, why.
type GigResult struct {
	Action GigAction
	Reason string
	Err    error
}

// GigLog is the exchange file, with the clock that stamps its records.
type GigLog struct {
	Path  string
	clock *hlcClock
	last  map[string]GigRecord // newest record per id, read from the file once and kept up to date
}

// DefaultGigsPath is where records go unless --gigs says otherwise: a spot in the user's config folder that
// both picr and triplog can reach.
func DefaultGigsPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "deliverd", "exchange", "gigs.jsonl"), nil
}

// OpenGigLog opens (without creating) the exchange file at path, with its clock kept in clockDir ("" keeps
// it in memory only).
func OpenGigLog(path, clockDir string) (*GigLog, error) {
	if path == "" {
		return nil, errors.New("no path for the gig file")
	}
	clock, err := openHLCClock(clockDir)
	if err != nil {
		return nil, err
	}
	g := &GigLog{Path: path, clock: clock}
	if err := g.load(); err != nil {
		return nil, err
	}
	return g, nil
}

// load reads the file: the newest record of each id, and the clock is moved past any hlc it wrote.
func (g *GigLog) load() error {
	g.last = map[string]GigRecord{}
	f, err := os.Open(g.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		var rec GigRecord
		if json.Unmarshal(sc.Bytes(), &rec) != nil || rec.ID == "" {
			continue // a line that is not a record: leave it for whoever wrote it
		}
		if old, ok := g.last[rec.ID]; !ok || rec.HLC > old.HLC {
			g.last[rec.ID] = rec
		}
		g.clock.Observe(rec.HLC)
	}
	return sc.Err()
}

// plan says what Sync would do for r, and the record it would write (without hlc). It changes nothing.
func (g *GigLog) plan(r Route) (rec GigRecord, act GigAction, reason string) {
	last, known := g.last[r.ID]
	if r.ID == "" {
		known = false
	}
	if !r.Accepted() {
		if known && !last.Deleted {
			rec = last
			rec.Deleted = true
			return rec, GigRetracted, ""
		}
		return rec, GigNone, ""
	}
	if strings.TrimSpace(r.Carrier) == "" {
		return rec, GigSkipped, "no carrier (triplog needs it to place the gig in a session)"
	}
	rec = GigRecordFor(r)
	switch {
	case !known || last.Deleted:
		return rec, GigRecorded, ""
	case !last.sameContent(rec):
		return rec, GigUpdated, ""
	}
	return rec, GigNone, ""
}

// Plan is plan for callers that only want to know.
func (g *GigLog) Plan(r Route) GigResult {
	_, act, reason := g.plan(r)
	return GigResult{Action: act, Reason: reason}
}

// Sync brings the file up to date with route r: it gives an accepted route its id, and appends a record,
// an update or a tombstone when what the file says differs from the route. The route is changed only to
// give it an id; a failure to write leaves the route's acceptance as it was.
func (g *GigLog) Sync(r *Route, at time.Time) GigResult {
	rec, act, reason := g.plan(*r)
	switch act {
	case GigNone, GigSkipped:
		return GigResult{Action: act, Reason: reason}
	}
	if r.ID == "" {
		r.ID = newUUID()
		rec.ID = r.ID
	}
	hlc, err := g.clock.Next(at)
	if err != nil {
		return GigResult{Action: GigNone, Err: fmt.Errorf("the gig clock could not be saved: %w", err)}
	}
	rec.HLC = hlc
	if err := g.append(rec); err != nil {
		return GigResult{Action: GigNone, Err: err}
	}
	return GigResult{Action: act}
}

// Retract writes a tombstone for a route that is going away (deleted or cut), when the file has it live.
func (g *GigLog) Retract(r Route, at time.Time) GigResult {
	r.BidAcceptedAt = time.Time{}
	return g.Sync(&r, at)
}

// append writes one line with a single O_APPEND write, so a reader never sees half of it.
func (g *GigLog) append(rec GigRecord) error {
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(g.Path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(g.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	g.last[rec.ID] = rec
	return nil
}

// shownPath is the file's place for a status line, with the home folder as ~.
func (g *GigLog) shownPath() string {
	return filepath.Join(displayDir(filepath.Dir(g.Path)), filepath.Base(g.Path))
}

// Say is the status-line sentence for a result, "" when there is nothing to say.
func (g *GigLog) Say(res GigResult) string {
	switch {
	case res.Err != nil:
		return fmt.Sprintf("the gig was NOT recorded for triplog (%v); the acceptance itself is kept", res.Err)
	case res.Action == GigRecorded:
		return "gig recorded for triplog in " + g.shownPath()
	case res.Action == GigUpdated:
		return "gig updated for triplog in " + g.shownPath()
	case res.Action == GigRetracted:
		return "gig withdrawn from triplog (tombstone written to " + g.shownPath() + ")"
	case res.Action == GigSkipped:
		return "no gig record for triplog: " + res.Reason
	}
	return ""
}
