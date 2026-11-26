// The pay limits: what a realistic pay is, worked out from the offers in the saved sets. They decide when a
// Pay typed as a whole number is read as cents (2995 is $29.95), and when a pay is flagged as outside what
// has been seen (route.go: PayMaxDollars, PayMinDollars, PaySeenLow, PaySeenMedian, PaySeenHigh). The
// route.go values are the starting ones; a refresh writes the new ones to .paylimits.json beside the saved
// sets, and they are applied at startup. A refresh happens by itself every PayLimitsMonths (the periodic
// table's "Pay limits" row) and on demand with picr --pay-limits (reports) and --pay-limits --write (saves).
//
// A refresh only reads pays inside the current limits, so one mistyped pay cannot raise the ceiling: the
// limits widen only as far as real offers reach.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

var (
	// PayMaxFactor is how many times the highest pay seen the ceiling is: past that, a whole number is cents.
	PayMaxFactor = 2.5
	// PayMinFactor is how much of the lowest pay seen the floor is.
	PayMinFactor = 0.67
	// PayCeilingStep is what the ceiling is rounded up to, in dollars.
	PayCeilingStep = 50.0
	// MinPayLimitOffers is how many offers a refresh needs before it changes anything.
	MinPayLimitOffers = 20
	// PayLimitsDate is when the limits above were last worked out (2026-11-16 for the built-in ones).
	PayLimitsDate = time.Date(2026, time.November, 16, 0, 0, 0, 0, time.UTC)
)

// PayLimitsMonths is how often the limits are refreshed.
const PayLimitsMonths = 6

// PayLimits are the limits and the pays they came from.
type PayLimits struct {
	Offers   int       `json:"offers"`
	Low      float64   `json:"low"`    // the lowest pay seen
	Median   float64   `json:"median"` // the median pay
	High     float64   `json:"high"`   // the highest pay seen
	Max      float64   `json:"max"`    // PayMaxDollars: High x PayMaxFactor, rounded up
	Min      float64   `json:"min"`    // PayMinDollars: Low x PayMinFactor, rounded down
	Computed time.Time `json:"computed"`
}

// CurrentPayLimits are the limits in force now.
func CurrentPayLimits() PayLimits {
	return PayLimits{Low: PaySeenLow, Median: PaySeenMedian, High: PaySeenHigh, Max: PayMaxDollars, Min: PayMinDollars, Computed: PayLimitsDate}
}

// Apply makes these the limits in force.
func (l PayLimits) Apply() {
	PaySeenLow, PaySeenMedian, PaySeenHigh = l.Low, l.Median, l.High
	PayMaxDollars, PayMinDollars, PayLimitsDate = l.Max, l.Min, l.Computed
}

// ComputePayLimits works the limits out from the offers: only the usable ones inside the limits in force count
// (see the file header), and there must be MinPayLimitOffers of them.
func ComputePayLimits(routes []Route, now time.Time) (PayLimits, error) {
	var pays []float64
	for _, r := range routes {
		if r.Pay >= PayMinDollars && r.Pay <= PayMaxDollars {
			pays = append(pays, r.Pay)
		}
	}
	if len(pays) < MinPayLimitOffers {
		return PayLimits{}, fmt.Errorf("only %d offers with a usable pay; %d are needed to work out the limits", len(pays), MinPayLimitOffers)
	}
	l := PayLimits{Offers: len(pays), Low: pays[0], High: pays[0], Median: median(pays), Computed: now}
	for _, p := range pays {
		l.Low, l.High = math.Min(l.Low, p), math.Max(l.High, p)
	}
	l.Max = math.Ceil(l.High*PayMaxFactor/PayCeilingStep) * PayCeilingStep
	l.Min = math.Max(math.Floor(l.Low*PayMinFactor), 1)
	return l, nil
}

const payLimitsFile = ".paylimits.json"

func (s Store) payLimitsPath() string { return filepath.Join(s.Dir, payLimitsFile) }

// LoadPayLimits reads the saved limits; ok is false when none are saved.
func (s Store) LoadPayLimits() (l PayLimits, ok bool, err error) {
	if s.Dir == "" {
		return l, false, nil
	}
	data, err := os.ReadFile(s.payLimitsPath())
	if errors.Is(err, os.ErrNotExist) {
		return l, false, nil
	}
	if err != nil {
		return l, false, err
	}
	if err := json.Unmarshal(data, &l); err != nil || l.Max <= 0 || l.Min <= 0 || l.Min >= l.Max {
		return PayLimits{}, false, fmt.Errorf("%s is not valid", payLimitsFile)
	}
	return l, true, nil
}

// SavePayLimits writes the limits, through a temporary file like the settings.
func (s Store) SavePayLimits(l PayLimits) error {
	if s.Dir == "" {
		return errors.New("saving is unavailable: no config directory (use --dir)")
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(l, "", "  ")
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
	return os.Rename(tmp.Name(), s.payLimitsPath())
}

// savedOffers is every route of every saved set with the repeats left out.
func savedOffers(store Store) ([]Route, error) {
	names, err := allSets(store)
	if err != nil {
		return nil, err
	}
	var all []Route
	for _, name := range names {
		if routes, err := store.Load(name); err == nil {
			all = append(all, routes...)
		}
	}
	kept, _ := Dedupe(all)
	return kept, nil
}

// savedOffersFrom is savedOffers with the set each offer was first seen in (a set's file name, without .json).
func savedOffersFrom(store Store) ([]Route, []string, error) {
	names, err := allSets(store)
	if err != nil {
		return nil, nil, err
	}
	var all []Route
	var from []string
	for _, name := range names {
		if routes, err := store.Load(name); err == nil {
			for _, r := range routes {
				all, from = append(all, r), append(from, name)
			}
		}
	}
	kept, _ := Dedupe(all)
	sets := make([]string, len(kept))
	for i, k := range kept {
		for j, r := range all {
			if sameOffer(k, r) {
				sets[i] = from[j]
				break
			}
		}
	}
	return kept, sets, nil
}

// RefreshPayLimits works the limits out from the saved sets. With write it saves and applies them.
func RefreshPayLimits(store Store, now time.Time, write bool) (old, next PayLimits, err error) {
	old = CurrentPayLimits()
	routes, err := savedOffers(store)
	if err != nil {
		return old, PayLimits{}, err
	}
	if next, err = ComputePayLimits(routes, now); err != nil {
		return old, PayLimits{}, err
	}
	if write {
		if err = store.SavePayLimits(next); err != nil {
			return old, next, err
		}
		next.Apply()
	}
	return old, next, nil
}

// reportPayLimits is the output of picr --pay-limits.
func reportPayLimits(w io.Writer, old, next PayLimits, err error, write bool) {
	row := func(label string, o, n float64) {
		mark := ""
		if o != n {
			mark = "  <- changes"
		}
		fmt.Fprintf(w, "  %-34s %9s %9s%s\n", label, money(o), money(n), mark)
	}
	if err != nil {
		fmt.Fprintln(w, "Pay limits not changed:", err)
		return
	}
	fmt.Fprintf(w, "Pay limits from %d offers in the saved sets (in force: worked out %s):\n", next.Offers, old.Computed.Format("2006-01-02"))
	fmt.Fprintf(w, "  %-34s %9s %9s\n", "", "in force", "from sets")
	row("lowest pay seen", old.Low, next.Low)
	row("median pay", old.Median, next.Median)
	row("highest pay seen", old.High, next.High)
	row(fmt.Sprintf("ceiling (highest x %g, up to %g)", PayMaxFactor, PayCeilingStep), old.Max, next.Max)
	row(fmt.Sprintf("floor (lowest x %g)", PayMinFactor), old.Min, next.Min)
	if write {
		fmt.Fprintln(w, "Saved to", payLimitsFile, "beside the saved sets; picr uses them from its next start.")
	} else {
		fmt.Fprintln(w, "Nothing saved: add --write to save these.")
	}
}

// payLimitsMsg is a finished refresh.
type payLimitsMsg struct {
	old, next PayLimits
	err       error
}

func refreshPayLimitsCmd(store Store, now time.Time) tea.Cmd {
	return func() tea.Msg {
		old, next, err := RefreshPayLimits(store, now, true)
		return payLimitsMsg{old: old, next: next, err: err}
	}
}

// autoPayLimits is the startup refresh: only when the periodic row is due and there are saved sets to read.
func (m model) autoPayLimits() tea.Cmd {
	if m.store.Dir == "" {
		return nil
	}
	for _, r := range m.periodicRows() {
		if r.Item.ID == payLimitsID && r.State >= dueNow {
			return refreshPayLimitsCmd(m.store, m.now())
		}
	}
	return nil
}

const payLimitsID = "paylimits"

// applyPayLimits files a finished refresh: marks the periodic item checked and says what moved.
func (m *model) applyPayLimits(msg payLimitsMsg) {
	if msg.err != nil {
		m.status = info("Pay limits: " + msg.err.Error())
		return
	}
	if m.checked == nil {
		m.checked = map[string]time.Time{}
	}
	m.checked[payLimitsID] = m.now()
	if err := m.store.SavePeriodic(m.checked); err != nil {
		m.err = err
		return
	}
	m.status = info(fmt.Sprintf("Pay limits refreshed from %d offers: ceiling %s, floor %s (was %s and %s)",
		msg.next.Offers, money(msg.next.Max), money(msg.next.Min), money(msg.old.Max), money(msg.old.Min)))
}
