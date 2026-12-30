// Merging two shifts into one, for when one shift was split in two (for example a gig imported on one device before it
// had synced the shift already open on another), and picking which of several open shifts is the one being worked.

package core

import (
	"errors"
	"fmt"
	"strings"
)

// CurrentSession picks the shift being worked from the open ones (newest first, as OpenSessions gives them): the one with
// the latest entry, or the newest when none has any. So an empty shift never hides one with entries.
func CurrentSession(st Store, open []Session) (Session, error) {
	if len(open) == 0 {
		return Session{}, errors.New("no open shift")
	}
	best, latest := open[0], int64(0)
	for _, s := range open {
		es, err := st.Entries(s.ID)
		if err != nil {
			return Session{}, err
		}
		for _, e := range es {
			if !e.OccurredAt.IsZero() && e.OccurredAt.UnixNano() > latest {
				best, latest = s, e.OccurredAt.UnixNano()
			}
		}
	}
	return best, nil
}

// Merge is what merging two shifts does.
type Merge struct {
	From, Into Session // as they are now
	Result     Session // Into as it will be; From is deleted
	Entries    []Entry // moved from From
	gigs       []Gig
}

// findSession finds a live shift by its id or the start of it.
func findSession(st Store, prefix string) (Session, error) {
	open, err := st.OpenSessions()
	if err != nil {
		return Session{}, err
	}
	ended, err := st.EndedSessions()
	if err != nil {
		return Session{}, err
	}
	var found []Session
	for _, s := range append(open, ended...) {
		if prefix != "" && strings.HasPrefix(s.ID, strings.ToLower(prefix)) {
			found = append(found, s)
		}
	}
	if len(found) != 1 {
		return Session{}, fmt.Errorf("%d shifts have an id starting %q; need exactly one", len(found), prefix)
	}
	return found[0], nil
}

// PlanMerge works out moving everything in shift from into shift into, without writing. Into keeps its own details and
// takes from's where it has none. Its start becomes the time of its first entry after the merge, and it stays open or
// ended as it was.
func PlanMerge(st Store, from, into string) (Merge, error) {
	var m Merge
	var err error
	if m.From, err = findSession(st, from); err != nil {
		return m, err
	}
	if m.Into, err = findSession(st, into); err != nil {
		return m, err
	}
	if m.From.ID == m.Into.ID {
		return m, errors.New("both ids name the same shift")
	}
	if m.Entries, err = st.Entries(m.From.ID); err != nil {
		return m, err
	}
	kept, err := st.Entries(m.Into.ID)
	if err != nil {
		return m, err
	}
	if m.gigs, err = st.SessionGigs(m.From.ID); err != nil {
		return m, err
	}
	r := m.Into
	if r.Carrier == nil {
		r.Carrier = m.From.Carrier
	}
	if r.Vehicle == nil {
		r.Vehicle = m.From.Vehicle
	}
	if r.StartOdometer == nil {
		r.StartOdometer = m.From.StartOdometer
	}
	r.PayCents += m.From.PayCents
	first := r.StartedAt
	found := false
	for _, e := range append(kept, m.Entries...) {
		if !e.OccurredAt.IsZero() && (!found || e.OccurredAt.Before(first)) {
			first, found = e.OccurredAt, true
		}
	}
	r.StartedAt = first
	m.Result = r
	return m, nil
}

// ApplyMerge writes a plan: the entries and gigs move to Into, and From is deleted.
func ApplyMerge(st Store, m Merge) error {
	for _, e := range m.Entries {
		e.SessionID = m.Into.ID
		if err := ValidateEntry(e); err != nil {
			return fmt.Errorf("entry %s: %w", e.ID, err)
		}
	}
	if err := st.PutSession(m.Result); err != nil {
		return err
	}
	for _, e := range m.Entries {
		e.SessionID = m.Into.ID
		if err := st.PutEntry(e); err != nil {
			return err
		}
	}
	for _, g := range m.gigs {
		id := m.Into.ID
		if err := st.LinkGig(g.ID, &id); err != nil {
			return err
		}
	}
	return st.DeleteSession(m.From.ID)
}
