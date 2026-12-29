// Gigs: the accepted gigs picr writes to the exchange file (one JSON record per line, appended whenever a
// bid is accepted, edited or un-accepted). This reads the log, merges it by id and hlc, and plans and applies
// what it means here: a gig is stored, and a recent one joins the open session for its carrier, or starts a
// session. It never writes to the file, and importing twice changes nothing.

package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"
	"time"
)

// GigWindow is how recent an acceptance must be to start or join a session. An older one (for example a
// backfill of past gigs) is only stored.
const GigWindow = 12 * time.Hour

// Gig is an accepted gig as picr recorded it. Pay and Miles are what the gig quoted: they are shown beside
// the real figures and never added into them.
type Gig struct {
	ID          string
	HLC         string // the sender's stamp, kept as is
	Deleted     bool   // a tombstone: the gig was un-accepted, or its route deleted
	AcceptedAt  time.Time
	Carrier     string // as picr wrote it ("Roadie"); see NormalizeCarrier
	Vendor      string
	Origin      string
	Destination string
	Notes       string
	Source      string
	PayCents    int     // quoted
	Miles       float64 // quoted: the route's own miles, not odometer miles
	Deliveries  int
	// SessionID is the session this gig started or joined. It is local to this device, not part of the record.
	SessionID *string
}

type gigLine struct {
	ID          string  `json:"id"`
	HLC         string  `json:"hlc"`
	Deleted     bool    `json:"deleted"`
	AcceptedAt  string  `json:"accepted_at"`
	Carrier     string  `json:"carrier"`
	Vendor      string  `json:"vendor"`
	PayCents    int     `json:"pay_cents"`
	Miles       float64 `json:"miles"`
	Deliveries  int     `json:"deliveries"`
	Origin      string  `json:"origin"`
	Destination string  `json:"destination"`
	Notes       string  `json:"notes"`
	Source      string  `json:"source"`
}

// GigLog is what reading the exchange file found.
type GigLog struct {
	Winners map[string]Gig // per id, the record with the highest hlc
	Lines   int            // complete, valid lines read
	Skipped int            // lines that were blank-free but unusable (not JSON, no id or hlc, ...)
}

// NormalizeCarrier maps picr's free-text carrier to one of Carriers: Roadie, DoorDash and Walmart Spark
// by name, anything else is "other". A bare "Walmart" is a vendor, not a carrier.
func NormalizeCarrier(s string) string {
	switch strings.ToLower(strings.Join(strings.Fields(s), "")) {
	case "roadie":
		return "roadie"
	case "doordash":
		return "doordash"
	case "spark", "walmartspark", "sparkdriver":
		return "spark"
	}
	return "other"
}

// ReadGigLog reads the log. It ignores blank lines, lines that are not usable records, unknown JSON fields,
// and a last line with no newline (picr may still be writing it; the next read gets it).
func ReadGigLog(r io.Reader) (GigLog, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return GigLog{}, err
	}
	if i := bytes.LastIndexByte(data, '\n'); i >= 0 {
		data = data[:i+1]
	} else {
		data = nil
	}
	log := GigLog{Winners: map[string]Gig{}}
	for _, raw := range bytes.Split(data, []byte("\n")) {
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 {
			continue
		}
		g, ok := parseGigLine(raw)
		if !ok {
			log.Skipped++
			continue
		}
		log.Lines++
		if old, seen := log.Winners[g.ID]; !seen || g.HLC > old.HLC {
			log.Winners[g.ID] = g
		}
	}
	return log, nil
}

func parseGigLine(raw []byte) (Gig, bool) {
	var l gigLine
	if json.Unmarshal(raw, &l) != nil || !uuidRe.MatchString(l.ID) {
		return Gig{}, false
	}
	if _, _, ok := parseHLC(l.HLC); !ok {
		return Gig{}, false
	}
	g := Gig{ID: strings.ToLower(l.ID), HLC: l.HLC, Deleted: l.Deleted, Carrier: l.Carrier, Vendor: l.Vendor,
		Origin: l.Origin, Destination: l.Destination, Notes: l.Notes, Source: l.Source,
		PayCents: l.PayCents, Miles: l.Miles, Deliveries: l.Deliveries}
	if t, err := time.Parse(time.RFC3339, l.AcceptedAt); err == nil {
		g.AcceptedAt = t.UTC()
	} else if !l.Deleted {
		return Gig{}, false // a live gig needs its time; a tombstone does not
	}
	if !l.Deleted && (strings.TrimSpace(l.Carrier) == "" || l.PayCents < 0) {
		return Gig{}, false
	}
	return g, true
}

// ReadGigFile reads the log at path. A file that does not exist yet means nothing to import.
func ReadGigFile(path string) (GigLog, error) {
	fh, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return GigLog{Winners: map[string]Gig{}}, nil
	}
	if err != nil {
		return GigLog{}, err
	}
	defer fh.Close()
	return ReadGigLog(fh)
}

// Kinds of change a gig record makes.
const (
	GigNew       = "new"       // not stored yet (or stored as a tombstone): stored, and may start or join a session
	GigUpdated   = "updated"   // newer than the stored live gig: its fields are replaced
	GigRemoved   = "removed"   // a tombstone newer than the stored live gig
	GigForgotten = "forgotten" // a tombstone for a gig never stored: remembered so an older live record cannot revive it
	GigSame      = "same"      // already stored with this hlc
	GigStale     = "stale"     // older than what is stored: ignored
)

// GigItem is what one gig record does.
type GigItem struct {
	Gig  Gig
	Kind string
	// For a new live gig: "start" a session for its carrier, "join" the open session SessionID, or "" to just
	// store it (an old acceptance). Adopt is set when the joined session had no carrier yet and takes this one.
	Session   string
	SessionID string
	Adopt     bool
}

// GigPlan is what importing a log would do.
type GigPlan struct {
	Items   []GigItem
	Skipped int
}

// Count returns how many items are of one kind.
func (p GigPlan) Count(kind string) int {
	n := 0
	for _, it := range p.Items {
		if it.Kind == kind {
			n++
		}
	}
	return n
}

// Starts and Joins count the new gigs that start or join a session.
func (p GigPlan) Starts() int { return p.countSession("start") }
func (p GigPlan) Joins() int  { return p.countSession("join") }

func (p GigPlan) countSession(what string) int {
	n := 0
	for _, it := range p.Items {
		if it.Kind == GigNew && it.Session == what {
			n++
		}
	}
	return n
}

func sessionCarrierIs(s Session, carrier string) bool {
	return s.Carrier != nil && *s.Carrier == carrier
}

// PlanGigs compares the log's winning records with the store, without writing. Sessions that a new gig would
// start are given ids here, so a second gig in the same plan joins the first one's session.
func PlanGigs(st Store, log GigLog, now time.Time) (GigPlan, error) {
	open, err := st.OpenSessions()
	if err != nil {
		return GigPlan{}, err
	}
	plan := GigPlan{Skipped: log.Skipped}
	gigs := make([]Gig, 0, len(log.Winners))
	for _, g := range log.Winners {
		gigs = append(gigs, g)
	}
	sort.Slice(gigs, func(a, b int) bool {
		if !gigs[a].AcceptedAt.Equal(gigs[b].AcceptedAt) {
			return gigs[a].AcceptedAt.Before(gigs[b].AcceptedAt)
		}
		return gigs[a].ID < gigs[b].ID
	})
	for _, g := range gigs {
		old, err := st.Gig(g.ID)
		if err != nil {
			return plan, err
		}
		it := GigItem{Gig: g}
		switch {
		case old != nil && g.HLC == old.HLC:
			it.Kind = GigSame
		case old != nil && g.HLC < old.HLC:
			it.Kind = GigStale
		case g.Deleted && old != nil && !old.Deleted:
			it.Kind = GigRemoved
		case g.Deleted:
			it.Kind = GigForgotten
		case old != nil && !old.Deleted:
			it.Kind = GigUpdated
		default:
			it.Kind = GigNew
			if g.AcceptedAt.After(now.Add(-GigWindow)) && !g.AcceptedAt.After(now.Add(5*time.Minute)) {
				it.Session, it.SessionID, it.Adopt = chooseSession(&open, NormalizeCarrier(g.Carrier), g.AcceptedAt)
			}
		}
		plan.Items = append(plan.Items, it)
	}
	return plan, nil
}

// chooseSession picks where a new gig goes among the open sessions (newest first): the one for the same
// carrier, else one with no carrier yet (it takes this gig's), else a new session. A new session is added
// to open so later gigs in the same plan join it.
func chooseSession(open *[]Session, carrier string, acceptedAt time.Time) (what, id string, adopt bool) {
	for _, s := range *open {
		if sessionCarrierIs(s, carrier) {
			return "join", s.ID, false
		}
	}
	for i, s := range *open {
		if s.Carrier == nil {
			c := carrier
			(*open)[i].Carrier = &c
			return "join", s.ID, true
		}
	}
	s := Session{ID: NewID(), StartedAt: acceptedAt, Carrier: &carrier}
	*open = append([]Session{s}, *open...)
	return "start", s.ID, false
}

// GigResult is what applying a plan did, enough to undo the session changes.
type GigResult struct {
	Started []Session // sessions this created
	Joined  []Gig     // gigs that joined an open session
	Adopted []Session // sessions that had no carrier, as they were before taking one
	Stored  int       // gigs stored with no session (old acceptances)
	Updated int
	Removed int
}

// Anything says whether applying changed a session or stored a gig.
func (r GigResult) Anything() bool {
	return len(r.Started)+len(r.Joined)+len(r.Adopted)+r.Stored+r.Updated+r.Removed > 0
}

// ApplyGigs writes a plan. Re-applying an applied plan finds every gig "same" and does nothing.
func ApplyGigs(st Store, plan GigPlan) (GigResult, error) {
	var res GigResult
	open, err := st.OpenSessions()
	if err != nil {
		return res, err
	}
	byID := map[string]Session{}
	for _, s := range open {
		byID[s.ID] = s
	}
	for _, it := range plan.Items {
		g := it.Gig
		st.ObserveHLC(g.HLC)
		switch it.Kind {
		case GigSame, GigStale:
			continue
		case GigUpdated, GigRemoved, GigForgotten:
			if old, err := st.Gig(g.ID); err != nil {
				return res, err
			} else if old != nil {
				g.SessionID = old.SessionID
			}
			if err := st.PutGig(g); err != nil {
				return res, err
			}
			switch it.Kind {
			case GigUpdated:
				res.Updated++
			case GigRemoved:
				res.Removed++
			}
		case GigNew:
			switch it.Session {
			case "start":
				s, ok := byID[it.SessionID]
				if !ok {
					c := NormalizeCarrier(g.Carrier)
					s = Session{ID: it.SessionID, StartedAt: g.AcceptedAt, Carrier: &c}
					if err := st.PutSession(s); err != nil {
						return res, err
					}
					byID[s.ID] = s
					res.Started = append(res.Started, s)
				}
				id := s.ID
				g.SessionID = &id
				res.Joined = append(res.Joined, g)
			case "join":
				s, ok := byID[it.SessionID]
				if !ok {
					break // the session ended since the plan was made: store the gig on its own
				}
				if it.Adopt && s.Carrier == nil {
					res.Adopted = append(res.Adopted, s)
					c := NormalizeCarrier(g.Carrier)
					s.Carrier = &c
					if err := st.PutSession(s); err != nil {
						return res, err
					}
					byID[s.ID] = s
				}
				id := s.ID
				g.SessionID = &id
				res.Joined = append(res.Joined, g)
			default:
				res.Stored++
			}
			if g.SessionID == nil && it.Session != "" {
				res.Stored++
			}
			if err := st.PutGig(g); err != nil {
				return res, err
			}
		}
	}
	return res, nil
}

// UndoGigs reverses the session changes of an applied plan: a session it started is deleted (refused if it
// already has entries), every gig it linked is unlinked, and a carrier it gave a session is taken back.
// The gigs stay stored, so importing the log again does not redo it.
func UndoGigs(st Store, res GigResult) error {
	for _, s := range res.Started {
		entries, err := st.Entries(s.ID)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			return fmt.Errorf("the session already has %d entries; end or delete them instead", len(entries))
		}
	}
	for _, g := range res.Joined {
		if err := st.LinkGig(g.ID, nil); err != nil {
			return err
		}
	}
	for _, s := range res.Started {
		if err := st.DeleteSession(s.ID); err != nil {
			return err
		}
	}
	for _, s := range res.Adopted {
		if err := st.PutSession(s); err != nil {
			return err
		}
	}
	return nil
}

// Report is the plan in words, one line per gig that changes something, in local time.
func (p GigPlan) Report() string {
	var b strings.Builder
	for _, it := range p.Items {
		if it.Kind == GigSame || it.Kind == GigStale {
			continue
		}
		g := it.Gig
		fmt.Fprintf(&b, "  %-9s %s %-8s %s", it.Kind, g.AcceptedAt.Local().Format("01-02 15:04"), g.Carrier, g.Vendor)
		if !g.Deleted {
			fmt.Fprintf(&b, "  quoted %s, %.1f mi", cents(g.PayCents), g.Miles)
		}
		switch it.Session {
		case "start":
			b.WriteString("  -> starts a session")
		case "join":
			b.WriteString("  -> joins the open session")
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "%d new (%d start a session, %d join one), %d updated, %d removed, %d unchanged, %d ignored as older, %d unusable lines\n",
		p.Count(GigNew), p.Starts(), p.Joins(), p.Count(GigUpdated), p.Count(GigRemoved)+p.Count(GigForgotten),
		p.Count(GigSame), p.Count(GigStale), p.Skipped)
	return b.String()
}
