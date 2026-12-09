// History: the review of finished sessions. One row per session with its start and end, hours, miles and
// money, plus the same totals grouped by carrier and overall.

package core

import (
	"sort"
	"strings"
	"time"
)

// NoCarrier labels the group of sessions that never had a carrier chosen.
const NoCarrier = "none"

// SessionRow is one finished session with its rollup.
type SessionRow struct {
	Session    Session
	Summary    Summary
	Carrier    string  // the session's carrier, or NoCarrier
	Deliveries int     // completed deliveries (a cancel is not one)
	Cancels    []Entry // the canceled deliveries, in time order
	// Origin is where the first pickup was ("Store, City, ST": its store and its address, whichever are
	// recorded) and Destination where the last delivery went (its address, else its store); "" when not recorded.
	Origin, Destination string
	// Notes are the notes written on the session's entries, in time order, joined with "; ".
	Notes string
}

// Totals adds up sessions. Rates are nil when their denominator is zero.
type Totals struct {
	Label        string
	Sessions     int
	Deliveries   int
	Cancels      int
	DurationSec  int64
	GapSec       int64 // not worked: out of the rates
	Miles        float64
	GrossCents   int64
	ExpenseCents int64
	NetCents     int64
	GrossPerHour *float64
	NetPerHour   *float64
	GrossPerMile *float64
	NetPerMile   *float64
}

// History is the whole review.
type History struct {
	Rows      []SessionRow      // newest first
	ByCarrier []Totals          // most gross first
	ByDay     map[string]Totals // by DayKey of the session's start (local time)
	All       Totals
}

// DayKey is the local calendar day a session started on, the key of History.ByDay.
func DayKey(t time.Time) string { return t.In(time.Local).Format("2006-01-02") }

// BuildHistory summarizes every ended session. Each session counts toward its own carrier; an entry that
// overrides the carrier still counts there (hours and miles belong to the session, not to a single entry).
func BuildHistory(st Store, now time.Time) (History, error) {
	sessions, err := st.EndedSessions()
	if err != nil {
		return History{}, err
	}
	var h History
	by := map[string]*Totals{}
	days := map[string]*Totals{}
	h.All.Label = "All"
	for _, s := range sessions {
		entries, err := st.Entries(s.ID)
		if err != nil {
			return History{}, err
		}
		row := SessionRow{Session: s, Summary: Summarize(s, entries, now), Carrier: NoCarrier}
		if s.Carrier != nil && *s.Carrier != "" {
			row.Carrier = *s.Carrier
		}
		var notes []string
		for _, e := range entries {
			if n := strings.TrimSpace(deref(e.Note)); n != "" {
				notes = append(notes, n)
			}
			switch e.Action {
			case ActionDelivery:
				row.Deliveries++
			case ActionCancel:
				row.Cancels = append(row.Cancels, e)
			}
			switch e.Action {
			case ActionPickup:
				if row.Origin == "" {
					row.Origin = joinText(e.Vendor, e.Address)
				}
			case ActionDelivery:
				if p := firstText(e.Address, e.Vendor); p != "" {
					row.Destination = p
				}
			}
		}
		row.Notes = strings.Join(notes, "; ")
		h.Rows = append(h.Rows, row)
		t := by[row.Carrier]
		if t == nil {
			t = &Totals{Label: row.Carrier}
			by[row.Carrier] = t
		}
		t.add(row.Summary, row.Deliveries, len(row.Cancels))
		k := DayKey(s.StartedAt)
		if days[k] == nil {
			days[k] = &Totals{Label: k}
		}
		days[k].add(row.Summary, row.Deliveries, len(row.Cancels))
		h.All.add(row.Summary, row.Deliveries, len(row.Cancels))
	}
	for _, t := range by {
		t.finish()
		h.ByCarrier = append(h.ByCarrier, *t)
	}
	sort.Slice(h.ByCarrier, func(i, j int) bool {
		a, b := h.ByCarrier[i], h.ByCarrier[j]
		if a.GrossCents != b.GrossCents {
			return a.GrossCents > b.GrossCents
		}
		return a.Label < b.Label
	})
	h.ByDay = map[string]Totals{}
	for k, t := range days {
		t.finish()
		h.ByDay[k] = *t
	}
	h.All.finish()
	return h, nil
}

func (t *Totals) add(s Summary, deliveries, cancels int) {
	t.Sessions++
	t.Deliveries += deliveries
	t.Cancels += cancels
	t.DurationSec += s.DurationSec
	t.GapSec += s.GapSec
	t.Miles += s.Miles
	t.GrossCents += s.GrossCents
	t.ExpenseCents += s.ExpenseCents
	t.NetCents += s.NetCents
}

func (t *Totals) finish() {
	hours := float64(t.DurationSec-t.GapSec) / 3600
	t.GrossPerHour, t.NetPerHour = rate(t.GrossCents, hours), rate(t.NetCents, hours)
	t.GrossPerMile, t.NetPerMile = rate(t.GrossCents, t.Miles), rate(t.NetCents, t.Miles)
}

// firstText is the first of the two that is set and not empty, or "".
func firstText(a, b *string) string {
	for _, p := range []*string{a, b} {
		if p != nil && *p != "" {
			return *p
		}
	}
	return ""
}

// joinText joins the ones that are set with ", ".
func joinText(parts ...*string) string {
	var out []string
	for _, p := range parts {
		if p != nil && *p != "" {
			out = append(out, *p)
		}
	}
	return strings.Join(out, ", ")
}
