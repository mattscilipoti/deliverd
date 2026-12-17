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
	Do       string // what to do, in a sentence or two: the reminder shown with the item
	Example  string // an example command or key press that does it (a worked example for the ones you do by hand)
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
	{ID: "gas", Label: "Gas price", Period: "weekly", Field: 1, Do: "Runs itself at startup, weekly, once an EIA key is set (the EIA key field). Without one, read the week's price and type it into Gas $/gal.",
		Example: "Ctrl+G on the Gas $/gal field fetches it now (or p in the table)", Auto: true, Runnable: true,
		Dates: func(s Settings) []time.Time { return []time.Time{s.GasFetched} },
		Next:  func(last time.Time) time.Time { return last.Add(gasRefresh) }},
	{ID: "aaa", Label: "AAA default", Period: "yearly", Field: 1, Do: "Read the \"Washington (entire metro area)\" regular price on AAA's page. If it moved, change DefaultGasPerGal and DefaultsUpdated in settings.go (and the row in COSTS.md), then Ctrl+T.",
		Example: "curl -s 'https://gasprices.aaa.com/?state=DC' \\\n  | grep -i -A2 washington", Where: "gasprices.aaa.com/?state=DC",
		Dates: func(Settings) []time.Time { return []time.Time{DefaultsUpdated} }, Next: yearly},
	{ID: "irs", Label: "IRS rate", Period: "Jan/Jul", Field: 2, Do: "Read the IRS business rate for the new half-year, type it into IRS $/mile, save, then Ctrl+T.",
		Example: "curl -s https://www.irs.gov/tax-professionals/standard-mileage-rates \\\n  | grep -i -m3 'cents per mile'", Where: "irs.gov/tax-professionals/standard-mileage-rates",
		Dates: func(s Settings) []time.Time { return []time.Time{DefaultsUpdated, s.IRSSetAt} }, Next: nextJanJul},
	{ID: "mpg", Label: "Your mpg", Period: "yearly", Field: 0, Do: "Work out your own average from your fuel log: miles since the last fill divided by gallons. Type it into the vehicle's Your mpg (the costs screen or V), then Ctrl+T.",
		Example: "echo \"scale=1; 412 / 9.9\" | bc    # 412 miles on 9.9 gal: 41.6 mpg", Where: "your own fuel log and odometer",
		Dates: func(s Settings) []time.Time { return []time.Time{s.MPGSetAt, mpgReported(s.Vehicle)} }, Next: yearly},
	{ID: "epa", Label: "EPA rating", Period: "yearly", Field: 0, Do: "Look the rating up again for the active vehicle (the Vehicles screen, V, finds it from the year, make and model), or read it on the site, then Ctrl+T.",
		Example: "open https://www.fueleconomy.gov and search 2013 Toyota Prius v", Where: "fueleconomy.gov",
		Dates: func(s Settings) []time.Time { return []time.Time{s.Vehicle.EPAAt} }, Next: yearly},
	{ID: "maint", Label: "Maintenance", Period: "yearly", Field: 3, Do: "Add up what you spent on maintenance, repairs and tires over the year and divide by the miles driven; type it into Wear $/mile, then Ctrl+T.",
		Example: "echo \"scale=3; 1240 / 9800\" | bc    # $1,240 over 9,800 miles: 0.126", Where: "your service records",
		Dates:    func(s Settings) []time.Time { return []time.Time{s.WearSetAt} },
		Next:     yearly,
		FirstDue: time.Date(2027, time.August, 6, 0, 0, 0, 0, time.UTC)},
	{ID: "zip", Label: "ZIP table", Period: "yearly", Field: 6, Do: "Download the newest Census Gazetteer ZCTA file and rebuild the ZIP table; commit data/zcta.csv.gz and set ZCTARetrieved in periodic.go, then Ctrl+T.",
		Example: "python3 -I data/build_zcta.py 2026_Gaz_zcta_national.txt \\\n  data/zcta.csv.gz", Where: "census.gov Gazetteer, then data/build_zcta.py (README)",
		Dates: func(Settings) []time.Time { return []time.Time{ZCTARetrieved} }, Next: yearly},
	{ID: fedTaxID, Label: "Fed tax", Period: "yearly", Field: firstTaxField, Do: "Runs itself at startup when due (every January 1). If it says CHANGED, read the page, update Fed tax %, State tax % and County tax % if the rates moved, save, then Ctrl+T.",
		Example: "Ctrl+G on the Fed tax % field looks now", Auto: true, Runnable: true, Where: "irs.gov/filing/federal-income-tax-rates-and-brackets",
		Dates: func(Settings) []time.Time { return []time.Time{TaxRulesDate} }, Next: nextNewYear},
	{ID: mdTaxID, Label: "MD tax", Period: "yearly", Field: firstTaxField + 1, Do: "Runs itself at startup when due (every January 1). If it says CHANGED, read the memo, update the state and county rates if they moved, save, then Ctrl+T.",
		Example: "Ctrl+G on the State tax % field looks now", Auto: true, Runnable: true, Where: "marylandcomptroller.gov (withholding information memo, rate Tax Alert)",
		Dates: func(Settings) []time.Time { return []time.Time{TaxRulesDate} }, Next: nextNewYear},
	{ID: payLimitsID, Label: "Pay limits", Period: "6 months", Field: -1, Do: "Runs itself at startup when due. To look first or run it by hand: the first command reports what the saved sets give against the limits in force, the second saves them.",
		Example: "picr --pay-limits     then     picr --pay-limits --write", Auto: true, Where: "picr --pay-limits (add --write to save)",
		Dates: func(Settings) []time.Time { return []time.Time{PayLimitsDate} },
		Next:  func(last time.Time) time.Time { return last.AddDate(0, PayLimitsMonths, 0) }},
	{ID: vendorUsualID, Label: "Vendor usual deliveries", Period: "weekly", Field: -1, Do: "Runs itself at startup, and on the minute tick of a picr left open, when a week old: the median delivery count of each vendor with 3 or more saved offers, which the many-deliveries alert uses (1.5 times it). To work it out again at once, delete .vendorusual.json beside the saved sets and restart.",
		Example: "rm ~/.config/deliverd/picr/.vendorusual.json     then restart picr", Auto: true, Where: ".vendorusual.json beside the saved sets",
		Dates: func(Settings) []time.Time { return []time.Time{vendorUsualDate} },
		Next:  func(last time.Time) time.Time { return last.AddDate(0, 0, VendorUsualDays) }},
	{ID: "pace", Label: "Pace floor", Period: "yearly", Field: -1, Do: "Look at the fastest minutes per delivery among your saved offers. If many are under the floor (the pace alert fires on them), fix the typos or lower MinMinutesPerDelivery in warnings.go and set MinMinutesPerDeliveryDate to today.",
		Example: "picr --pace", Where: "picr --pace (fastest minutes per delivery in your saved offers; the floor is MinMinutesPerDelivery in warnings.go)",
		Dates: func(Settings) []time.Time { return []time.Time{MinMinutesPerDeliveryDate} }, Next: yearly},
	{ID: "vendors", Label: "Vendor names", Period: "3 months", Field: -1, Do: "Report the count of each version of each vendor name, then the suspects: names saved in more than one case, and names that may be one vendor (same first word), with their file and route (--verbose lists every vendor). Make the case variants one spelling with --write; fix the lookalikes by hand in the files shown. Running it marks the item checked.",
		Example: "picr --vendors     then     picr --vendors --write     (--verbose: all vendors)", Where: "picr --vendors (reports; add --write to make case variants one spelling; it lists names that may be the same vendor, for you to fix by hand)",
		Dates: func(Settings) []time.Time { return nil },
		Next:  func(last time.Time) time.Time { return last.AddDate(0, 3, 0) }},
	{ID: "costs", Label: "Costs check", Period: "3 months", Field: -1, Do: "Look over each cost on the costs screen; saving them (Enter through the fields) resets this.",
		Example: "g, then Enter through each cost",
		Dates:   func(s Settings) []time.Time { return []time.Time{s.UpdatedAt} },
		Next:    func(last time.Time) time.Time { return last.AddDate(0, CostsStaleMonths, 0) }},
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

// sortedPeriodic is the rows in the order the table shows them: soonest due first.
func (m model) sortedPeriodic() []periodicRow {
	rows := m.periodicRows()
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Next.Before(rows[j].Next) })
	return rows
}

// shownItems are the rows the costs screen is about now: the one the cursor is on in the table, or, in the form, the
// ones that belong to the cost the cursor is on.
func (m model) shownItems() []periodicRow {
	if m.inTable {
		if rows := m.sortedPeriodic(); m.tableSel >= 0 && m.tableSel < len(rows) {
			return rows[m.tableSel : m.tableSel+1]
		}
		return nil
	}
	return m.itemsFor(m.costFocus)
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
	rows := m.sortedPeriodic()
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
		focused := !m.inTable && r.Item.Field == m.costFocus || m.inTable && rank == m.tableSel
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

// howLines is the reminder for an item: what to do, then an example, wrapped and dim.
func howLines(p Periodic, indent string) string {
	var b strings.Builder
	for _, l := range wrapWords(p.Label+" ("+p.Period+"): "+p.Do, 76) {
		b.WriteString(dimStyle.Render(indent+l) + "\n")
	}
	for i, l := range strings.Split(p.Example, "\n") {
		if p.Example == "" {
			break
		}
		lead := "  e.g. "
		if i > 0 {
			lead = "       "
		}
		b.WriteString(dimStyle.Render(indent+lead+l) + "\n")
	}
	return b.String()
}

// periodicCheck is, for the focused cost, where to check each of its items and the keys that act on them.
func (m model) periodicCheck(field int) string { return m.periodicDetails(m.itemsFor(field)) }

// periodicDetails is, for the rows the screen is about, where to check each, what to do and an example, and the keys.
func (m model) periodicDetails(rows []periodicRow) string {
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
	for _, r := range rows {
		b.WriteString(howLines(r.Item, "  "))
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
func (m *model) markChecked(field int) string { return m.markCheckedRows(m.itemsFor(field)) }

// markCheckedRows records today as the day these items were checked.
func (m *model) markCheckedRows(rows []periodicRow) string {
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
func (m model) runPeriodic(field int) (tea.Cmd, string) { return m.runPeriodicRows(m.itemsFor(field)) }

// runPeriodicRows does what code can for these items, or says where to check.
func (m model) runPeriodicRows(rows []periodicRow) (tea.Cmd, string) {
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

// MarkChecked notes that the item id was checked at at, as Ctrl+T does, for the items a command does (picr --vendors).
func MarkChecked(s Store, id string, at time.Time) error {
	checked, err := s.LoadPeriodic()
	if err != nil {
		return err
	}
	checked[id] = at
	return s.SavePeriodic(checked)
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
		return errors.New("saving is unavailable: no config directory (use --dir)")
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
