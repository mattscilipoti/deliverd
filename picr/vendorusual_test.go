// Tests for the vendors' usual delivery counts (vendorusual.go): the limit a vendor's route must pass to have
// "many deliveries", the weekly refresh, the stored file, and the alert's wording and verdict.

package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// withUsual puts medians in force for a test and takes them out after.
func withUsual(t *testing.T, at time.Time, vendors map[string]VendorUsual) {
	t.Helper()
	was, wasAt := vendorUsual, vendorUsualDate
	VendorUsualSet{Computed: at, Vendors: vendors}.Apply()
	t.Cleanup(func() { vendorUsual, vendorUsualDate = was, wasAt })
}

var usualDay = time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)

func TestManyLimitIsOneAndAHalfTimesTheVendorsMedianElseTheFlatEight(t *testing.T) {
	withUsual(t, usualDay, map[string]VendorUsual{
		"roadiexd": {Offers: 52, Median: 30},
		"odd":      {Offers: 9, Median: 31}, // 1.5 x 31 = 46.5: the ceiling is 47
		"tiny":     {Offers: 8, Median: 1},  // 1.5 x 1 = 2: under the 8 everyone needs
		"few":      {Offers: MinGroupN - 1, Median: 40},
	})
	for _, c := range []struct {
		vendor string
		want   float64
	}{
		{"RoadieXD", 45}, {"  roadiexd ", 45}, // 1.5 x 30, however it is spelled
		{"odd", 47}, {"tiny", 8}, // the ceiling of 1.5 x the median; and never under 8
		{"Few", 8}, {"Someone new", 8}, {"", 8}, // no usual count of its own: the flat limit
	} {
		if got, _ := ManyLimit(c.vendor); got != c.want {
			t.Errorf("%q: limit %v, want %v", c.vendor, got, c.want)
		}
	}
	if _, u := ManyLimit("roadiexd"); u.Offers != 52 || u.Median != 30 {
		t.Errorf("the vendor's own median is returned for the alert's wording: %+v", u)
	}
	if _, u := ManyLimit("tiny"); u.Offers != 0 {
		t.Errorf("the 8 set this limit, not the median, so the wording must not blame the median: %+v", u)
	}
}

func TestManyFollowsTheVendorsLimit(t *testing.T) {
	withUsual(t, usualDay, map[string]VendorUsual{"roadiexd": {Offers: 52, Median: 30}, "home depot": {Offers: 8, Median: 1}})
	for _, c := range []struct {
		vendor string
		n      int
		want   bool
	}{
		{"RoadieXD", 45, false}, {"RoadieXD", 46, true}, // over 1.5 x 30, not over 8
		{"Home Depot", 8, false}, {"Home Depot", 9, true}, // 1.5 x 1 is under 8: the 8 holds
		{"Walmart", 8, false}, {"Walmart", 9, true}, // no median: the flat 8
		{"", 9, true},
	} {
		if got := (Route{Vendor: c.vendor, Deliveries: c.n}).Many(); got != c.want {
			t.Errorf("%s with %d: Many = %v, want %v", c.vendor, c.n, got, c.want)
		}
	}
	old := VendorManyFactor
	defer func() { VendorManyFactor = old }()
	VendorManyFactor = 2
	if (Route{Vendor: "RoadieXD", Deliveries: 60}).Many() || !(Route{Vendor: "RoadieXD", Deliveries: 61}).Many() {
		t.Error("the factor is a variable: 2 x 30 is 60")
	}
}

func TestComputeVendorUsualNeedsEnoughOffersAndIgnoresTheBlankVendor(t *testing.T) {
	var rs []Route
	for _, n := range []int{20, 30, 40} {
		rs = append(rs, Route{Vendor: "RoadieXD", Deliveries: n})
	}
	rs = append(rs, Route{Vendor: " roadiexd ", Deliveries: 50}) // the same vendor, spelled differently: four offers, median 35
	rs = append(rs, Route{Vendor: "Two", Deliveries: 3}, Route{Vendor: "Two", Deliveries: 4})
	rs = append(rs, Route{Vendor: "Zeros", Deliveries: 0}, Route{Vendor: "Zeros"}, Route{Vendor: "Zeros"})
	rs = append(rs, Route{Deliveries: 5}, Route{Deliveries: 5}, Route{Deliveries: 5}) // no vendor
	got := ComputeVendorUsual(rs, usualDay)
	if u, ok := got.Vendors["roadiexd"]; !ok || u.Offers != 4 || u.Median != 35 {
		t.Errorf("roadiexd: %+v %v", u, ok)
	}
	if len(got.Vendors) != 1 || !got.Computed.Equal(usualDay) {
		t.Errorf("only a vendor with %d offers that have a count gets one: %+v", MinGroupN, got)
	}
}

func TestRefreshWorksOutSavesAndStartsUpFromTheFile(t *testing.T) {
	withUsual(t, time.Time{}, nil)
	store := Store{Dir: t.TempDir()}
	var rs []Route
	for i, n := range []int{10, 12, 14} {
		rs = append(rs, Route{Pay: 50 + float64(i), Miles: 20 + float64(i), Duration: time.Hour + time.Duration(i)*time.Minute, Deliveries: n, Vendor: "Big Co"})
	}
	if err := store.Save("set", rs); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.LoadVendorUsual(); ok {
		t.Fatal("a file before any refresh")
	}
	set, err := RefreshVendorUsual(store, usualDay)
	if err != nil || set.Vendors["big co"].Median != 12 {
		t.Fatalf("%+v %v", set, err)
	}
	if _, u := ManyLimit("Big Co"); u.Offers != 0 {
		t.Error("a refresh applies nothing itself: the model does, in its own update")
	}
	got, ok, err := store.LoadVendorUsual()
	if err != nil || !ok || got.Vendors["big co"].Offers != 3 || !got.Computed.Equal(usualDay) {
		t.Fatalf("loaded %+v %v %v", got, ok, err)
	}
	got.Apply()
	if limit, _ := ManyLimit("Big Co"); limit != 18 {
		t.Errorf("1.5 x 12 = 18, got %v", limit)
	}
}

func TestAnUnreadableFileIsReportedNotUsed(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	if err := writeFile(store.vendorUsualPath(), "{not json"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.LoadVendorUsual(); ok || err == nil || !strings.Contains(err.Error(), "delete it") {
		t.Errorf("ok %v err %v", ok, err)
	}
}

func TestTheRowIsDueEveryWeekAndARefreshMarksItChecked(t *testing.T) {
	withUsual(t, usualDay, map[string]VendorUsual{"x": {Offers: 3, Median: 5}})
	m := newModel(Store{Dir: t.TempDir()})
	var row periodicRow
	for _, r := range m.periodicRows() {
		if r.Item.ID == vendorUsualID {
			row = r
		}
	}
	if !row.Item.Auto || row.Next.Format("2006-01-02") != "2026-12-21" {
		t.Errorf("row %+v", row)
	}
	m.now = func() time.Time { return usualDay.AddDate(0, 0, 3) }
	if m.autoVendorUsual() != nil {
		t.Error("worked out three days ago, and a refresh starts")
	}
	m.now = func() time.Time { return usualDay.AddDate(0, 0, 8) }
	if m.autoVendorUsual() == nil {
		t.Error("a week old, and nothing starts: a picr left open would never refresh")
	}
	later := usualDay.AddDate(0, 0, 8)
	m.applyVendorUsual(vendorUsualMsg{set: VendorUsualSet{Computed: later, Vendors: map[string]VendorUsual{"y": {Offers: 4, Median: 9}}}})
	if limit, _ := ManyLimit("y"); limit != 14 { // ceiling of 1.5 x 9
		t.Errorf("not in force: %v", limit)
	}
	if !m.checked[vendorUsualID].Equal(m.now()) || m.autoVendorUsual() != nil {
		t.Error("done, and it is due again")
	}
	if m.status != "" {
		t.Errorf("a weekly refresh that worked is silent, got %q", m.status)
	}
}

func TestAFailedRefreshSaysSoOnceAndIsNotRetriedEveryMinute(t *testing.T) {
	withUsual(t, time.Time{}, nil)
	m := newModel(Store{Dir: t.TempDir()})
	if m.autoVendorUsual() == nil {
		t.Fatal("never worked out, and nothing starts")
	}
	m.applyVendorUsual(vendorUsualMsg{err: errors.New("disk full")})
	if !strings.Contains(m.status, "Vendor usual deliveries: disk full") {
		t.Errorf("status %q", m.status)
	}
	if m.autoVendorUsual() != nil {
		t.Error("tried again at the next minute tick")
	}
}

func TestTheAlertNamesTheVendorsUsualAndItsSource(t *testing.T) {
	withUsual(t, usualDay, map[string]VendorUsual{"roadiexd": {Offers: 52, Median: 30}})
	big := clean(dup(60, 12, 8*time.Hour, 50))
	big.Vendor = "RoadieXD"
	text := func(r Route) string {
		for _, w := range Warnings([]Route{r}, []int{0}, Settings{}) {
			if w.Kind == AlertMany {
				return w.Text
			}
		}
		return ""
	}
	// 50 deliveries is over 45 (1.5 x 30)
	if got := text(big); !strings.Contains(got, "50 deliveries, more than 45 (1.5 × RoadieXD's usual 30, the median of 52 offers, worked out 2026-12-14)") {
		t.Errorf("text %q", got)
	}
	big.Deliveries = 40 // over 8, under 45: the vendor's own limit decides
	if got := text(big); got != "" {
		t.Errorf("40 is not many for RoadieXD: %q", got)
	}
	other := clean(dup(60, 12, 8*time.Hour, 12))
	other.Vendor = "Newcomer"
	if got := text(other); !strings.Contains(got, "12 deliveries, more than 8:") {
		t.Errorf("a vendor with no usual count keeps the flat wording: %q", got)
	}
}

func TestAVendorsUsualBigRouteIsNotLoweredButAnotherVendorsIs(t *testing.T) {
	withUsual(t, usualDay, map[string]VendorUsual{"roadiexd": {Offers: 52, Median: 30}})
	mk := func(vendor string) Route {
		r := clean(dup(60, 12, 8*time.Hour, 20))
		r.Vendor = vendor
		return r
	}
	if !anyRow(kindsOf([]Route{mk("Newcomer")}, Settings{}), AlertMany) {
		t.Fatal("20 deliveries from a vendor with no usual count is many")
	}
	if anyRow(kindsOf([]Route{mk("RoadieXD")}, Settings{}), AlertMany) {
		t.Error("20 deliveries from RoadieXD, whose usual is 30, is not many")
	}
}
