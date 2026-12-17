// What a vendor's usual delivery count is, for the "many deliveries" alert. A route has many deliveries when its
// count is over the ceiling of VendorManyFactor (1.5) times the median count of that vendor's saved offers, and
// never under ManyDeliveries (8) for anyone: a vendor whose median is 1 or 2 still needs more than 8. A vendor with
// fewer than MinGroupN offers, a route with no vendor, or no stored medians at all use ManyDeliveries as it is.
// The medians are worked out from the saved sets once a week (VendorUsualDays; the periodic table's "Vendor usual
// deliveries" row) and kept in .vendorusual.json beside the saved sets, so a verdict does not move because one more
// offer was typed in: it can only move on a refresh. The file is a cache of what the sets already say, so deleting
// it only means the next start works it out again. Route.Many, the Del column and the alert all read the same
// stored medians (ManyLimit), so they always agree.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

var (
	// VendorManyFactor is how many times a vendor's usual (median) delivery count a route must pass to be "many".
	VendorManyFactor = 1.5
	// VendorUsualDays is how often the medians are worked out again.
	VendorUsualDays = 7
)

// vendorUsualDate is when the medians in force were worked out; the zero time means none are in force (so a
// refresh is due at once).
var vendorUsualDate time.Time

// vendorUsual is the medians in force, by vendor (lower case, trimmed).
var vendorUsual map[string]VendorUsual

// VendorUsual is one vendor's usual delivery count and the offers it came from.
type VendorUsual struct {
	Offers int     `json:"offers"`
	Median float64 `json:"median"`
}

// VendorUsualSet is the stored medians.
type VendorUsualSet struct {
	Computed time.Time              `json:"computed"`
	Vendors  map[string]VendorUsual `json:"vendors"`
}

func vendorUsualKey(vendor string) string { return strings.ToLower(strings.TrimSpace(vendor)) }

// Apply makes these the medians in force.
func (v VendorUsualSet) Apply() { vendorUsual, vendorUsualDate = v.Vendors, v.Computed }

// ManyLimit is the delivery count a route of this vendor must pass to have many deliveries: the ceiling of the
// factor times the vendor's median, but never under ManyDeliveries. When the vendor's own median set the limit,
// that median and how many offers it is of are returned too; when ManyDeliveries did (no median, too few offers,
// or a median whose limit is under it), usual is empty (zero offers).
func ManyLimit(vendor string) (limit float64, usual VendorUsual) {
	limit = float64(ManyDeliveries)
	if u, ok := vendorUsual[vendorUsualKey(vendor)]; ok && u.Offers >= MinGroupN {
		if own := math.Ceil(VendorManyFactor * u.Median); own > limit {
			return own, u
		}
	}
	return limit, VendorUsual{}
}

// ComputeVendorUsual works the medians out from the offers: each vendor with MinGroupN offers that have a
// delivery count. The blank vendor is not a vendor, so it has none.
func ComputeVendorUsual(routes []Route, now time.Time) VendorUsualSet {
	counts := map[string][]float64{}
	for _, r := range routes {
		if k := vendorUsualKey(r.Vendor); k != "" && r.Deliveries > 0 {
			counts[k] = append(counts[k], float64(r.Deliveries))
		}
	}
	set := VendorUsualSet{Computed: now, Vendors: map[string]VendorUsual{}}
	for k, c := range counts {
		if len(c) >= MinGroupN {
			set.Vendors[k] = VendorUsual{Offers: len(c), Median: median(c)}
		}
	}
	return set
}

const vendorUsualFile = ".vendorusual.json"

func (s Store) vendorUsualPath() string { return filepath.Join(s.Dir, vendorUsualFile) }

// LoadVendorUsual reads the stored medians; ok is false when none are stored.
func (s Store) LoadVendorUsual() (v VendorUsualSet, ok bool, err error) {
	if s.Dir == "" {
		return v, false, nil
	}
	data, err := os.ReadFile(s.vendorUsualPath())
	if errors.Is(err, os.ErrNotExist) {
		return v, false, nil
	}
	if err != nil {
		return v, false, err
	}
	if err := json.Unmarshal(data, &v); err != nil || v.Computed.IsZero() {
		return VendorUsualSet{}, false, fmt.Errorf("%s is not valid (delete it to work the medians out again)", vendorUsualFile)
	}
	return v, true, nil
}

// SaveVendorUsual writes the medians, through a temporary file like the settings.
func (s Store) SaveVendorUsual(v VendorUsualSet) error {
	if s.Dir == "" {
		return errors.New("saving is unavailable: no config directory (use --dir)")
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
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
	return os.Rename(tmp.Name(), s.vendorUsualPath())
}

// RefreshVendorUsual works the medians out from the saved sets and saves them. It does not apply them (the
// model does, on its own goroutine).
func RefreshVendorUsual(store Store, now time.Time) (VendorUsualSet, error) {
	routes, err := savedOffers(store)
	if err != nil {
		return VendorUsualSet{}, err
	}
	set := ComputeVendorUsual(routes, now)
	return set, store.SaveVendorUsual(set)
}

// vendorUsualMsg is a finished refresh.
type vendorUsualMsg struct {
	set VendorUsualSet
	err error
}

const vendorUsualID = "vendorusual"

// autoVendorUsual starts a refresh when the periodic row is due and there are saved sets to read. It is called at
// startup and on the minute tick, so a picr left open for a week refreshes too.
func (m model) autoVendorUsual() tea.Cmd {
	if m.store.Dir == "" {
		return nil
	}
	for _, r := range m.periodicRows() {
		if r.Item.ID == vendorUsualID && r.State >= dueNow && !m.vendorUsualFailed {
			store, now := m.store, m.now()
			return func() tea.Msg {
				set, err := RefreshVendorUsual(store, now)
				return vendorUsualMsg{set: set, err: err}
			}
		}
	}
	return nil
}

// applyVendorUsual puts a finished refresh in force and marks the periodic item checked. It says nothing unless
// it failed: it runs every week and moves no figure the person typed.
func (m *model) applyVendorUsual(msg vendorUsualMsg) {
	if msg.err != nil {
		m.vendorUsualFailed = true // not every minute: the next start tries again
		m.status = info("Vendor usual deliveries: " + msg.err.Error())
		return
	}
	msg.set.Apply()
	if m.checked == nil {
		m.checked = map[string]time.Time{}
	}
	m.checked[vendorUsualID] = m.now()
	if err := m.store.SavePeriodic(m.checked); err != nil {
		m.err = err
	}
}
