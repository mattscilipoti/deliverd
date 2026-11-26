// Periodic actions: the things picr needs redone now and then (the weekly gas price, the 3-month
// review of the costs, the IRS rate, the yearly checks) with how often, when last done, when next
// due and whether it runs itself (the gas price, and the federal and Maryland tax rules, see tax_check.go). They are shown for the focused field of the costs screen, where
// Ctrl+G updates one and Ctrl+T marks it checked. The registry is the one place that lists them.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// A Periodic is one thing to redo every so often.
type Periodic struct {
	ID       string
	Label    string
	Period   string // "weekly", "every 3 months", "Jan 1 and Jul 1", "yearly"
	Field    int    // the costs-screen field it belongs to, or -1 for the summary line only
	Auto     bool   // runs itself when it can (the gas price, with a key)
	Runnable bool   // Ctrl+G can do it; otherwise Ctrl+G says where to check
	Where    string // where to check, for one you do by hand
	// Dates are the dates the program already knows it was done (a saved price, a default's date).
	Dates func(s Settings) []time.Time
	// Next is when it is next due after it was last done.
	Next func(last time.Time) time.Time
	// FirstDue, if set, is the earliest it is due (the 2027 ask for your real maintenance cost).
	FirstDue time.Time
}

// ZCTARetrieved is when the embedded Census ZIP table was built (data/zcta.csv.gz).
var ZCTARetrieved = time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)

func yearly(last time.Time) time.Time { return last.AddDate(1, 0, 0) }

// nextJanJul is the next January 1 or July 1 after last: the IRS sets its rate then.
func nextJanJul(last time.Time) time.Time {
	y := last.Year()
	if last.Before(time.Date(y, time.July, 1, 0, 0, 0, 0, last.Location())) {
		return time.Date(y, time.July, 1, 0, 0, 0, 0, last.Location())
	}
	return time.Date(y+1, time.January, 1, 0, 0, 0, 0, last.Location())
}

var PeriodicItems = []Periodic{
	{ID: "gas", Label: "Gas price", Period: "weekly", Field: 1, Auto: true, Runnable: true,
		Dates: func(s Settings) []time.Time { return []time.Time{s.GasFetched} },
		Next:  func(last time.Time) time.Time { return last.Add(gasRefresh) }},
	{ID: "aaa", Label: "AAA default", Period: "yearly", Field: 1, Where: "gasprices.aaa.com/?state=DC",
		Dates: func(Settings) []time.Time { return []time.Time{DefaultsUpdated} }, Next: yearly},
	{ID: "irs", Label: "IRS rate", Period: "Jan/Jul", Field: 2, Where: "irs.gov/tax-professionals/standard-mileage-rates",
		Dates: func(s Settings) []time.Time { return []time.Time{DefaultsUpdated, s.IRSSetAt} }, Next: nextJanJul},
	{ID: "mpg", Label: "Your mpg", Period: "yearly", Field: 0, Where: "your own fuel log and odometer",
		Dates: func(s Settings) []time.Time { return []time.Time{s.MPGSetAt, mpgReported(s.Vehicle)} }, Next: yearly},
	{ID: "epa", Label: "EPA rating", Period: "yearly", Field: 0, Where: "fueleconomy.gov",
		Dates: func(s Settings) []time.Time { return []time.Time{s.Vehicle.EPAAt} }, Next: yearly},
	{ID: "maint", Label: "Maintenance", Period: "yearly", Field: 3, Where: "your service records",
		Dates:    func(s Settings) []time.Time { return []time.Time{s.WearSetAt} },
		Next:     yearly,
		FirstDue: time.Date(2027, time.August, 6, 0, 0, 0, 0, time.UTC)},
	{ID: "zip", Label: "ZIP table", Period: "yearly", Field: 6, Where: "census.gov Gazetteer, then data/build_zcta.py (README)",
		Dates: func(Settings) []time.Time { return []time.Time{ZCTARetrieved} }, Next: yearly},
	{ID: fedTaxID, Label: "Fed tax", Period: "yearly", Field: firstTaxField, Auto: true, Runnable: true, Where: "irs.gov/filing/federal-income-tax-rates-and-brackets",
		Dates: func(Settings) []time.Time { return []time.Time{TaxRulesDate} }, Next: nextNewYear},
	{ID: mdTaxID, Label: "MD tax", Period: "yearly", Field: firstTaxField + 1, Auto: true, Runnable: true, Where: "marylandcomptroller.gov (withholding information memo, rate Tax Alert)",
		Dates: func(Settings) []time.Time { return []time.Time{TaxRulesDate} }, Next: nextNewYear},
	{ID: payLimitsID, Label: "Pay limits", Period: "6 months", Field: -1, Auto: true, Where: "picr -pay-limits (add -write to save)",
		Dates: func(Settings) []time.Time { return []time.Time{PayLimitsDate} },
		Next:  func(last time.Time) time.Time { return last.AddDate(0, PayLimitsMonths, 0) }},
	{ID: "pace", Label: "Pace floor", Period: "yearly", Field: -1, Where: "picr -pace (fastest minutes per delivery in your saved offers; the floor is MinMinutesPerDelivery in warnings.go)",
		Dates: func(Settings) []time.Time { return []time.Time{MinMinutesPerDeliveryDate} }, Next: yearly},
	{ID: "vendors", Label: "Vendor names", Period: "3 months", Field: -1, Where: "picr -vendors (reports; add -write to make case variants one spelling; it lists names that may be the same vendor, for you to fix by hand)",
		Dates: func(Settings) []time.Time { return nil },
		Next:  func(last time.Time) time.Time { return last.AddDate(0, 3, 0) }},
	{ID: "costs", Label: "Costs check", Period: "3 months", Field: -1,
		Dates: func(s Settings) []time.Time { return []time.Time{s.UpdatedAt} },
		Next:  func(last time.Time) time.Time { return last.AddDate(0, CostsStaleMonths, 0) }},
}

// LastDone is the latest of the dates the program knows and the date you marked it checked
// (the zero time if none).
func (p Periodic) LastDone(s Settings, checked map[string]time.Time) time.Time {
	last := checked[p.ID]
	for _, d := range p.Dates(s) {
		if d.After(last) {
			last = d
		}
	}
	return last
}

// NextDue is when it is next due. Never done means due at once, unless FirstDue says later.
func (p Periodic) NextDue(last time.Time) time.Time {
	if !p.FirstDue.IsZero() && last.Before(p.FirstDue) {
		return p.FirstDue // a check before it was asked for does not count
	}
	if last.IsZero() {
		return last
	}
	return p.Next(last)
}

type dueState int

const (
	dueOK      dueState = iota
	dueSoon             // within a week
	dueNow              // today
	dueOverdue          // past
)

func day(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }

// daysUntil is whole calendar days from now to t: negative when t has passed.
func daysUntil(now, t time.Time) int {
	return int(day(t).Sub(day(now)).Hours() / 24)
}

func stateOf(now, next time.Time) dueState {
	if next.IsZero() {
		return dueNow // never done: due at once
	}
	switch d := daysUntil(now, next); {
	case d < 0:
		return dueOverdue
	case d == 0:
		return dueNow
	case d <= 7:
		return dueSoon
	}
	return dueOK
}

// span is a number of days in words, roughly: "3 days", "2 weeks", "4 months", "1 year".
func span(days int) string {
	if days < 0 {
		days = -days
	}
	n, unit := days, "day"
	switch {
	case days >= 360:
		n, unit = max(days/365, 1), "year"
	case days >= 60:
		n, unit = days/30, "month"
	case days >= 14:
		n, unit = days/7, "week"
	}
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s", n, unit)
}

// timeInWords says when t is from now: "today", "tomorrow", "in 3 days", "2 weeks ago".
func timeInWords(now, t time.Time) string {
	switch d := daysUntil(now, t); {
	case d == 0:
		return "today"
	case d == 1:
		return "tomorrow"
	case d == -1:
		return "yesterday"
	case d > 0:
		return "in " + span(d)
	default:
		return span(d) + " ago"
	}
}

// A periodicRow is one item worked out for now.
type periodicRow struct {
	Item  Periodic
	Last  time.Time
	Next  time.Time
	State dueState
}

func (m model) periodicRows() []periodicRow {
	var rows []periodicRow
	for _, it := range PeriodicItems {
		last := it.LastDone(m.settings, m.checked)
		next := it.NextDue(last)
		rows = append(rows, periodicRow{Item: it, Last: last, Next: next, State: stateOf(m.now(), next)})
	}
	return rows
}

// itemsFor are the rows for a costs-screen field.
func (m model) itemsFor(field int) []periodicRow {
	var out []periodicRow
	for _, r := range m.periodicRows() {
		if r.Item.Field == field {
			out = append(out, r)
		}
	}
	return out
}

// periodicTable is always on the costs screen, formatted like the routes table: a bold title and a
// dim line, a blank line, headings as a reversed band, a rank column, and the rows for the cost you
// are on underlined with a reversed rank. Soonest due first; yellow means due or late.
func (m model) periodicTable() string {
	rows := m.periodicRows()
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Next.Before(rows[j].Next) })
	due := 0
	for _, r := range rows {
		if r.State >= dueNow {
			due++
		}
	}
	title := "Periodic: soonest due first"
	if due > 0 {
		title += fmt.Sprintf(" (%d due)", due)
	}
	digits := rankDigits(len(rows))
	cells := func(label, how, every, last, next string) string {
		return fmt.Sprintf("%-11s %-6s %-8s %-23s %s", label, how, every, last, next)
	}
	head := fmt.Sprintf("%-*s ", digits+1, "#") + cells("Periodic", "how", "every", "last done", "next due")
	var lines []string
	for rank, r := range rows {
		how := "manual"
		if r.Item.Auto {
			how = "auto"
		}
		last := "never"
		if !r.Last.IsZero() {
			last = r.Last.Format(shortDate) + " (" + timeInWords(m.now(), r.Last) + ")"
		}
		next := "now"
		switch {
		case r.Next.IsZero():
		case r.State == dueOverdue:
			next = r.Next.Format(shortDate) + " (" + span(daysUntil(m.now(), r.Next)) + " late)"
		default:
			next = r.Next.Format(shortDate) + " (" + timeInWords(m.now(), r.Next) + ")"
		}
		style := lipgloss.NewStyle()
		if r.State >= dueNow {
			style = warnStyle
		}
		focused := r.Item.Field == m.costFocus
		if focused {
			style = style.Underline(true)
		}
		// One space after the rank, not the routes table's two: with ten rows the rank is two digits wide, and
		// the longest line must still fit 80 columns.
		rankCell := style.Render(fmt.Sprintf("%-*d ", digits, rank+1)) + style.Render(" ")
		if focused {
			rankCell = lipgloss.NewStyle().Reverse(true).Render(fmt.Sprintf("%-*d ", digits, rank+1)) + style.Render(" ")
		}
		lines = append(lines, rankCell+style.Render(cells(r.Item.Label, how, r.Item.Period, last, next)))
	}
	width := lipgloss.Width(head)
	for _, l := range lines {
		width = max(width, lipgloss.Width(l))
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render(title) + "\n")
	b.WriteString(dimStyle.Render("Underlined rows are for the cost you are on. Yellow: due or late.") + "\n\n")
	b.WriteString(lipgloss.NewStyle().Reverse(true).Bold(true).Render(padRight(head, width)) + "\n")
	for _, l := range lines {
		b.WriteString(l + "\n")
	}
	return b.String()
}

// periodicCheck is, for the focused cost, where to check each of its items and the keys that act on them.
func (m model) periodicCheck(field int) string {
	rows := m.itemsFor(field)
	if len(rows) == 0 {
		return ""
	}
	var b strings.Builder
	runnable := false
	for _, r := range rows {
		switch {
		case isTaxID(r.Item.ID):
			if c, ok := m.taxChecks[r.Item.ID]; ok {
				line := r.Item.Label + ": last looked " + c.At.Format(shortDate) + ": " + c.Summary
				if c.Changed {
					line += ". CHANGED: read " + r.Item.Where
				}
				for _, l := range wrapWords(line, 76) {
					b.WriteString(dimStyle.Render("  "+l) + "\n")
				}
			} else {
				for _, l := range wrapWords(r.Item.Label+": not looked at yet; checks itself when due. Source: "+r.Item.Where, 76) {
					b.WriteString(dimStyle.Render("  "+l) + "\n")
				}
			}
		case r.Item.ID == "gas" && r.Item.Runnable && (m.gas == nil || !m.gas.HasKey()):
			b.WriteString(dimStyle.Render("  "+r.Item.Label+": runs itself once there is an EIA key (the field below)") + "\n")
		case r.Item.Where != "":
			b.WriteString(dimStyle.Render("  "+r.Item.Label+": check "+r.Item.Where) + "\n")
		}
		runnable = runnable || r.Item.Runnable
	}
	keys := "Ctrl+T checked today"
	if runnable {
		keys = "Ctrl+G update now · " + keys
	}
	b.WriteString(dimStyle.Render("  "+keys) + "\n")
	return b.String()
}

// periodicWarning is the line on the main screen when something other than the costs review (which
// has its own warning) is due, or "".
func (m model) periodicWarning() string {
	var due []string
	for _, r := range m.periodicRows() {
		if r.State >= dueNow && r.Item.ID != "costs" && r.Item.ID != "gas" {
			due = append(due, r.Item.Label)
		}
	}
	if len(due) == 0 {
		return ""
	}
	return strings.Join(due, ", ") + " due: g shows when and how"
}

// markChecked records today as the day the items of a field were checked.
func (m *model) markChecked(field int) string {
	rows := m.itemsFor(field)
	if len(rows) == 0 {
		return ""
	}
	if m.checked == nil {
		m.checked = map[string]time.Time{}
	}
	var done []string
	for _, r := range rows {
		m.checked[r.Item.ID] = m.now()
		if c, ok := m.taxChecks[r.Item.ID]; ok && c.Changed { // read it: the next look compares with this one
			c.Changed = false
			m.taxChecks[r.Item.ID] = c
			if err := m.store.SaveTaxChecks(m.taxChecks); err != nil {
				m.err = err
			}
		}
		done = append(done, r.Item.Label)
	}
	if err := m.store.SavePeriodic(m.checked); err != nil {
		m.err = err
		return ""
	}
	next := rows[0].Item.NextDue(m.now())
	return fmt.Sprintf("%s checked %s, next due %s (%s)", strings.Join(done, " and "), m.now().Format(shortDate), next.Format(shortDate), timeInWords(m.now(), next))
}

// runPeriodic is Ctrl+G on a field: do what code can, or say where to check.
func (m model) runPeriodic(field int) (tea.Cmd, string) {
	rows := m.itemsFor(field)
	for _, r := range rows {
		switch {
		case isTaxID(r.Item.ID):
			if m.pages == nil {
				return nil, "The tax check is off. Check " + r.Item.Where + ", then Ctrl+T"
			}
			return taxCmd(m.pages, r.Item.ID, m.now(), false), "Looking at the " + r.Item.Label + " source…"
		case r.Item.Runnable && m.gas != nil:
			return fetchGas(m.gas, m.settings.HomeState, false), "Looking up this week's gas price…"
		}
	}
	for _, r := range rows {
		if r.Item.Where != "" {
			return nil, "Nothing runs for " + r.Item.Label + ". Check " + r.Item.Where + ", type the new value here, then Ctrl+T"
		}
	}
	return nil, "Nothing periodic for this field"
}

const periodicFile = ".periodic.json"

func (s Store) periodicPath() string { return filepath.Join(s.Dir, periodicFile) }

// LoadPeriodic reads the dates you marked items checked; none saved is an empty map.
func (s Store) LoadPeriodic() (map[string]time.Time, error) {
	out := map[string]time.Time{}
	if s.Dir == "" {
		return out, nil
	}
	data, err := os.ReadFile(s.periodicPath())
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return map[string]time.Time{}, fmt.Errorf("%s is not valid: %w", periodicFile, err)
	}
	return out, nil
}

// SavePeriodic writes the dates whole, through a temporary file, like the settings.
func (s Store) SavePeriodic(checked map[string]time.Time) error {
	if s.Dir == "" {
		return errors.New("saving is unavailable: no config directory (use -dir)")
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(checked, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.periodicPath())
}
