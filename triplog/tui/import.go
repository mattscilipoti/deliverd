// Import: reads a file of reviewed sessions and entries (written by scanin from handwritten logs), shows
// what importing it would do against the database, and writes it when asked. Ids come from the file, so
// importing the same file again changes nothing, and an entry whose row was corrected and exported again
// is updated in place.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// importFormat names the file layout; a file with another name is refused.
const importFormat = "triplog-import/1"

type importFile struct {
	Format   string          `json:"format"`
	Sessions []importSession `json:"sessions"`
}

type importSession struct {
	ID            string        `json:"id"`
	StartedAt     time.Time     `json:"started_at"`
	EndedAt       *time.Time    `json:"ended_at"`
	StartOdometer *float64      `json:"start_odometer"`
	EndOdometer   *float64      `json:"end_odometer"`
	SourceRef     string        `json:"source_ref"` // the scanned page, for the report
	Entries       []importEntry `json:"entries"`
}

type importEntry struct {
	ID             string     `json:"id"`
	OccurredAt     time.Time  `json:"occurred_at"`
	EndedAt        *time.Time `json:"ended_at"`
	Odometer       *float64   `json:"odometer"`
	Action         string     `json:"action"`
	Carrier        *string    `json:"carrier"`
	Vendor         *string    `json:"vendor"`
	Reason         *string    `json:"reason"`
	PayCents       int        `json:"pay_cents"`
	ExpenseCents   int        `json:"expense_cents"`
	ExpenseKind    *string    `json:"expense_kind"`
	Note           *string    `json:"note"`
	FollowUp       *string    `json:"follow_up"`
	GapBefore      *bool      `json:"gap_before"`
	Source         *string    `json:"source"`
	SourceRef      *string    `json:"source_ref"`
	ReadConfidence *int       `json:"read_confidence"`
}

// ReadImport decodes an import file, refusing unknown fields (a sign the two sides have drifted apart).
func ReadImport(r io.Reader) (importFile, error) {
	var f importFile
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return f, fmt.Errorf("read import file: %w", err)
	}
	if f.Format != importFormat {
		return f, fmt.Errorf("import file format is %q, want %q", f.Format, importFormat)
	}
	return f, nil
}

func (e importEntry) entry(sessionID string) Entry {
	return Entry{ID: e.ID, SessionID: sessionID, OccurredAt: e.OccurredAt, Odometer: e.Odometer, Action: e.Action,
		Carrier: e.Carrier, Vendor: e.Vendor, PayCents: e.PayCents, ExpenseCents: e.ExpenseCents, Reason: e.Reason, Note: e.Note,
		EndedAt: e.EndedAt, GapBefore: e.GapBefore, ExpenseKind: e.ExpenseKind, FollowUp: e.FollowUp,
		Source: e.Source, SourceRef: e.SourceRef, ReadConfidence: e.ReadConfidence}
}

// Change says what importing one entry does.
type Change struct {
	Session string   // the page the session came from
	Entry   Entry    // as it would be stored
	Kind    string   // "new", "changed" or "same"
	Fields  []string // for "changed": which fields differ from what is stored
}

// ImportPlan is what importing a file would do.
type ImportPlan struct {
	Sessions int
	Changes  []Change
	Missing  []Entry // stored entries of an imported session that the file no longer has; they are kept
	Errors   []string
}

// Count returns how many changes are of one kind.
func (p ImportPlan) Count(kind string) int {
	n := 0
	for _, c := range p.Changes {
		if c.Kind == kind {
			n++
		}
	}
	return n
}

// PlanImport compares a file with the store without writing anything.
func PlanImport(st Store, f importFile) (ImportPlan, error) {
	var p ImportPlan
	seen := map[string]bool{}
	for _, s := range f.Sessions {
		p.Sessions++
		if !uuidRe.MatchString(s.ID) || s.StartedAt.IsZero() {
			p.Errors = append(p.Errors, fmt.Sprintf("session %s: needs a uuid id and started_at", s.SourceRef))
			continue
		}
		have, err := st.Entries(s.ID)
		if err != nil {
			return p, err
		}
		stored := map[string]Entry{}
		for _, e := range have {
			stored[e.ID] = e
		}
		for _, ie := range s.Entries {
			e := ie.entry(s.ID)
			label := s.SourceRef
			if e.SourceRef != nil {
				label = *e.SourceRef
			}
			if seen[e.ID] {
				p.Errors = append(p.Errors, fmt.Sprintf("%s: the id appears twice in the file", label))
				continue
			}
			seen[e.ID] = true
			if err := validateEntry(e); err != nil {
				p.Errors = append(p.Errors, fmt.Sprintf("%s: %v", label, err))
				continue
			}
			old, ok := stored[e.ID]
			delete(stored, e.ID)
			c := Change{Session: s.SourceRef, Entry: e, Kind: "new"}
			if ok {
				if c.Fields = diffEntry(old, e); len(c.Fields) == 0 {
					c.Kind = "same"
				} else {
					c.Kind = "changed"
				}
			}
			p.Changes = append(p.Changes, c)
		}
		for _, e := range stored {
			p.Missing = append(p.Missing, e)
		}
	}
	return p, nil
}

// ApplyImport writes the new and changed entries and every session. It refuses a plan with errors, so a
// file is imported whole or not at all.
func ApplyImport(st Store, f importFile, p ImportPlan) error {
	if len(p.Errors) > 0 {
		return errors.New("the file has errors; nothing was imported")
	}
	for _, s := range f.Sessions {
		if err := st.PutSession(Session{ID: s.ID, StartedAt: s.StartedAt, EndedAt: s.EndedAt,
			StartOdometer: s.StartOdometer, EndOdometer: s.EndOdometer}); err != nil {
			return err
		}
	}
	for _, c := range p.Changes {
		if c.Kind == "same" {
			continue
		}
		if err := st.PutEntry(c.Entry); err != nil {
			return err
		}
	}
	return nil
}

// diffEntry names the fields on which two entries differ.
func diffEntry(a, b Entry) []string {
	var out []string
	add := func(name string, differs bool) {
		if differs {
			out = append(out, name)
		}
	}
	str := func(x, y *string) bool { return (x == nil) != (y == nil) || x != nil && *x != *y }
	flt := func(x, y *float64) bool { return (x == nil) != (y == nil) || x != nil && *x != *y }
	tm := func(x, y *time.Time) bool { return (x == nil) != (y == nil) || x != nil && fmtTime(*x) != fmtTime(*y) }
	add("occurred_at", fmtTime(a.OccurredAt) != fmtTime(b.OccurredAt))
	add("ended_at", tm(a.EndedAt, b.EndedAt))
	add("odometer", flt(a.Odometer, b.Odometer))
	add("action", a.Action != b.Action)
	add("carrier", str(a.Carrier, b.Carrier))
	add("vendor", str(a.Vendor, b.Vendor))
	add("reason", str(a.Reason, b.Reason))
	add("pay_cents", a.PayCents != b.PayCents)
	add("expense_cents", a.ExpenseCents != b.ExpenseCents)
	add("expense_kind", str(a.ExpenseKind, b.ExpenseKind))
	add("note", str(a.Note, b.Note))
	add("follow_up", str(a.FollowUp, b.FollowUp))
	add("gap_before", (a.GapBefore == nil) != (b.GapBefore == nil) || a.GapBefore != nil && *a.GapBefore != *b.GapBefore)
	add("source", str(a.Source, b.Source))
	add("source_ref", str(a.SourceRef, b.SourceRef))
	add("read_confidence", (a.ReadConfidence == nil) != (b.ReadConfidence == nil) || a.ReadConfidence != nil && *a.ReadConfidence != *b.ReadConfidence)
	return out
}

// Report is the plan in words, one line per new or changed entry, in local time.
func (p ImportPlan) Report() string {
	var b strings.Builder
	last := ""
	for _, c := range p.Changes {
		if c.Kind == "same" {
			continue
		}
		if c.Session != last {
			fmt.Fprintf(&b, "%s\n", c.Session)
			last = c.Session
		}
		e := c.Entry
		fmt.Fprintf(&b, "  %-7s %s %-8s", c.Kind, e.OccurredAt.Local().Format("15:04"), e.Action)
		if e.Vendor != nil {
			fmt.Fprintf(&b, " %s", *e.Vendor)
		}
		if e.PayCents > 0 {
			fmt.Fprintf(&b, " pay %s", cents(e.PayCents))
		}
		if e.ExpenseCents > 0 {
			kind := "expense"
			if e.ExpenseKind != nil {
				kind = *e.ExpenseKind
			}
			fmt.Fprintf(&b, " %s %s", kind, cents(e.ExpenseCents))
		}
		if e.FollowUp != nil {
			b.WriteString("  [follow up]")
		}
		if len(c.Fields) > 0 {
			fmt.Fprintf(&b, "  (%s)", strings.Join(c.Fields, ", "))
		}
		b.WriteString("\n")
	}
	for _, e := range p.Missing {
		fmt.Fprintf(&b, "  kept    %s %s: stored, but not in the file\n", e.OccurredAt.Local().Format("15:04"), e.Action)
	}
	for _, msg := range p.Errors {
		fmt.Fprintf(&b, "  ERROR   %s\n", msg)
	}
	fmt.Fprintf(&b, "%d sessions: %d new, %d changed, %d unchanged entries, %d errors\n",
		p.Sessions, p.Count("new"), p.Count("changed"), p.Count("same"), len(p.Errors))
	return b.String()
}

func cents(n int) string { return fmt.Sprintf("$%d.%02d", n/100, n%100) }

// runImport is the -import command: it reads the file, prints the plan, and writes only with apply.
func runImport(st Store, path string, apply bool, out io.Writer) error {
	fh, err := os.Open(path)
	if err != nil {
		return err
	}
	defer fh.Close()
	f, err := ReadImport(fh)
	if err != nil {
		return err
	}
	p, err := PlanImport(st, f)
	if err != nil {
		return err
	}
	fmt.Fprint(out, p.Report())
	if !apply {
		fmt.Fprintln(out, "dry run: nothing written (add -apply to import)")
		return nil
	}
	if err := ApplyImport(st, f, p); err != nil {
		return err
	}
	fmt.Fprintf(out, "imported %d new and %d changed entries\n", p.Count("new"), p.Count("changed"))
	return nil
}
