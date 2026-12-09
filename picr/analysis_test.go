package main

import (
	"strings"
	"testing"
	"time"
)

// A simple basis: gas $0.10/mi and wear $0.10/mi, so a mile costs $0.20 and the numbers work by hand.
func simpleSettings() Settings {
	return Settings{MPG: 40, GasPerGal: 4, WearPerMile: 0.10, IRSPerMile: 0.5, Basis: BasisRoute,
		FedRate: 0.12, StateRate: 0.0475, CountyRate: 0.027}
}

func offer(vendor string, miles, hours, pay float64) Route {
	return Route{Pay: pay, Miles: miles, Duration: time.Duration(hours * float64(time.Hour)), Deliveries: 1, Vendor: vendor, Carrier: "Roadie"}
}

func TestDedupeDropsTheSameOfferEnteredTwiceButNotTheSamePayOnAnotherDay(t *testing.T) {
	at := time.Date(2026, 11, 2, 10, 0, 0, 0, time.Local)
	a := offer("Walmart", 30, 1, 40)
	a.PostedAt = at
	b := a
	b.PostedAt = at.Add(2 * time.Hour)
	b.BidOfferedAt = at.Add(3 * time.Hour)
	c := a
	c.PostedAt = at.Add(48 * time.Hour) // the same pay two days on: another offer
	d := a
	d.Vendor = "CVS" // same numbers, another vendor
	kept, dropped := Dedupe([]Route{a, b, c, d})
	if len(kept) != 3 || dropped != 1 {
		t.Fatalf("kept %d dropped %d, want 3 and 1", len(kept), dropped)
	}
	if !kept[0].Offered() {
		t.Error("the duplicate that was bid on did not replace the plain one")
	}
}

func TestFilterRoutes(t *testing.T) {
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.Local)
	old, fresh, unposted := offer("A", 10, 1, 30), offer("A", 10, 1, 30), offer("A", 10, 1, 30)
	old.PostedAt, fresh.PostedAt = now.AddDate(0, 0, -20), now.Add(-time.Hour)
	fresh.BidOfferedAt = now
	unposted.BidAcceptedAt, unposted.BidOfferedAt = now, now
	free := offer("A", 10, 1, 0) // no pay: cannot be rated
	all := []Route{old, fresh, unposted, free}
	for _, c := range []struct {
		f    AnalysisFilter
		want int
	}{
		{AnalysisFilter{}, 3},
		{AnalysisFilter{Range: Range7d}, 1},
		{AnalysisFilter{Range: Range30d}, 2},
		{AnalysisFilter{Status: StatusBidOn}, 2},
		{AnalysisFilter{Status: StatusAccepted}, 1},
		{AnalysisFilter{Status: StatusBidOn, Range: Range7d}, 1},
	} {
		if got := len(FilterRoutes(all, c.f, now)); got != c.want {
			t.Errorf("%v: %d routes, want %d", c.f, got, c.want)
		}
	}
}

func TestSummarizeWorkedByHand(t *testing.T) {
	s := simpleSettings()
	// $50 over 20 mi in 1 h nets 50 - 4 = 46; $100 over 40 mi in 2 h nets 100 - 8 = 92: 138 over 3 h = 46/hr.
	sum := Summarize([]Route{offer("A", 20, 1, 50), offer("A", 40, 2, 100)}, s)
	if !near(sum.AvgPay, 75) || !near(sum.MedianPay, 75) || !near(sum.AvgNet, 69) || !near(sum.AvgHours, 1.5) || !near(sum.AvgMiles, 30) {
		t.Errorf("per offer: %+v", sum)
	}
	if sum.Offers != 2 || !near(sum.Pay, 150) || !near(sum.Hours, 3) || !near(sum.PerHour, 50) || !near(sum.NetPerHour, 46) || !near(sum.Net, 138) {
		t.Errorf("%+v", sum)
	}
	if want := s.Tax(offer("A", 20, 1, 50)).Total() + s.Tax(offer("A", 40, 2, 100)).Total(); !near(sum.Tax.Total(), want) {
		t.Errorf("tax %.2f, want %.2f", sum.Tax.Total(), want)
	}
}

func TestGoodLineIsTheTargetOrTheTopQuarter(t *testing.T) {
	s := simpleSettings()
	var rs []Route
	for _, pay := range []float64{20, 30, 40, 50, 60} { // 1 h, 10 mi: net = pay - 2
		rs = append(rs, offer("A", 10, 1, pay))
	}
	if g, rule := GoodLine(rs, s); !near(g, 48) || !strings.Contains(rule, "top quarter") { // 75th percentile of 18,28,38,48,58
		t.Errorf("good %.2f %q", g, rule)
	}
	s.NetHrTarget = 25
	if g, rule := GoodLine(rs, s); g != 25 || !strings.Contains(rule, "target") {
		t.Errorf("good %.2f %q", g, rule)
	}
}

func TestGroupByVendorAndTheClock(t *testing.T) {
	s := simpleSettings()
	mon := time.Date(2026, 11, 16, 14, 30, 0, 0, time.Local) // a Monday
	var rs []Route
	for i, pay := range []float64{30, 50, 70} {
		r := offer("Tractor Supply", 10, 1, pay)
		r.PostedAt = mon.AddDate(0, 0, i*7)
		rs = append(rs, r)
	}
	r := offer("tractor supply", 10, 1, 90) // case differs: the same vendor
	r.PostedAt = mon.Add(3 * time.Hour)
	r.ClosedAt = r.PostedAt.Add(20 * time.Minute)
	rs = append(rs, r)
	auto := offer("CVS", 10, 1, 40)
	auto.PostedAt = mon
	auto.ClosedAt = endOfDay(mon) // closed by the day ending, not by hand: no open time
	rs = append(rs, auto)

	groups := GroupBy(rs, s, 40, DimVendor, Bands{})
	SortGroups(groups, DimVendor, SortGroupMedian)
	if len(groups) != 2 || groups[0].Name != "Tractor Supply" || groups[0].N != 4 {
		t.Fatalf("%+v", groups)
	}
	g := groups[0]                                     // nets 28, 48, 68, 88: median 58, three of four at or above 40
	if !near(g.AvgPay, 60) || !near(g.MedianPay, 60) { // pays 30, 50, 70, 90
		t.Errorf("pay %v median %v", g.AvgPay, g.MedianPay)
	}
	if !near(g.MedianNPH, 58) || g.GoodN != 3 || g.OpenN != 1 || g.MedianOpen != 20*time.Minute {
		t.Errorf("%+v", g)
	}
	if groups[1].OpenN != 0 {
		t.Errorf("an auto-closed route counted as open for a time: %+v", groups[1])
	}
	hours := GroupBy(rs, s, 40, DimHour, Bands{})
	if len(hours) != 2 || hours[0].N+hours[1].N != 5 {
		t.Errorf("hours %+v", hours)
	}
	days := GroupBy(rs, s, 40, DimWeekday, Bands{})
	SortGroups(days, DimWeekday, SortGroupMedian)
	if days[0].Name != "Mon" {
		t.Errorf("weekdays start with %q, want Mon", days[0].Name)
	}
}

func TestLengthBands(t *testing.T) {
	b := Bands{}
	got := strings.Join(b.labels(), "|")
	if got != "<30 mi|30-60 mi|60-100 mi|100+ mi" {
		t.Errorf("labels %q", got)
	}
	for miles, want := range map[float64]int{5: 0, 29.9: 0, 30: 1, 59: 1, 60: 2, 100: 3, 250: 3} {
		if i := b.of(Route{Miles: miles}); i != want {
			t.Errorf("%g mi in band %d, want %d", miles, i, want)
		}
	}
	if i := (Bands{Hours: true}).of(Route{Duration: 90 * time.Minute}); i != 1 {
		t.Errorf("1.5 h in band %d, want 1", i)
	}
}

// Delta pays best on short routes and Omaha Steaks on long ones: the advice says so per vendor.
func TestAdviceSaysWhichVendorsPreferShortOrLongRoutes(t *testing.T) {
	s := simpleSettings()
	var rs []Route
	for i := 0; i < 3; i++ {
		rs = append(rs, offer("Delta", 20, 1, 45))        // net 41/hr
		rs = append(rs, offer("Delta", 120, 3, 60))       // net 12/hr... (60-24)/3
		rs = append(rs, offer("Omaha Steaks", 20, 1, 25)) // net 21/hr
		rs = append(rs, offer("Omaha Steaks", 120, 3, 140))
	}
	for i := range rs {
		rs[i].PostedAt = time.Date(2026, 11, 2+i, 9, 0, 0, 0, time.Local)
	}
	adv := BuildAdvice(rs, s, 30, Bands{})
	text := strings.Join(adv.Length, "\n")
	if !strings.Contains(text, "Delta: prefer <30 mi routes") || !strings.Contains(text, "Omaha Steaks: prefer 100+ mi routes") {
		t.Errorf("length advice:\n%s", text)
	}
	if !strings.Contains(text, "Overall:") {
		t.Errorf("no overall line:\n%s", text)
	}
}

func TestAdviceOnlySpeaksOfGroupsWithEnoughOffers(t *testing.T) {
	s := simpleSettings()
	var rs []Route
	for i := 0; i < MinGroupN; i++ {
		rs = append(rs, offer("Steady", 10, 1, 60)) // net 58
	}
	rs = append(rs, offer("Rare", 10, 1, 90), offer("Rare", 10, 1, 90)) // net 88, but two offers
	for i := 0; i < MinGroupN; i++ {
		rs = append(rs, offer("Poor", 10, 1, 15)) // net 13
	}
	adv := BuildAdvice(rs, s, 30, Bands{})
	take, watch := strings.Join(adv.Take, "\n"), strings.Join(adv.Watch, "\n")
	if !strings.Contains(take, "vendor Steady") || strings.Contains(take, "Rare") || strings.Contains(take, "Poor") {
		t.Errorf("take:\n%s", take)
	}
	if !strings.Contains(watch, "vendor Rare looks promising") || !strings.Contains(watch, "only 2 offers") {
		t.Errorf("watch:\n%s", watch)
	}
}

func TestAdviceNamesTheBestHours(t *testing.T) {
	was := Clock24
	Clock24 = true
	defer func() { Clock24 = was }()
	s := simpleSettings()
	var rs []Route
	day := time.Date(2026, 11, 2, 0, 0, 0, 0, time.Local)
	for i := 0; i < 3; i++ {
		good, poor := offer("V", 10, 1, 60), offer("V", 10, 1, 15)
		good.PostedAt = day.AddDate(0, 0, i).Add(7 * time.Hour)
		poor.PostedAt = day.AddDate(0, 0, i).Add(15 * time.Hour)
		rs = append(rs, good, poor)
	}
	adv := BuildAdvice(rs, s, 30, Bands{})
	if len(adv.Time) == 0 || !strings.Contains(adv.Time[0], "07:00") || strings.Contains(strings.Join(adv.Time, "\n"), "15:00") {
		t.Errorf("time advice: %v", adv.Time)
	}
}

func TestBestAndWorst(t *testing.T) {
	s := simpleSettings()
	var rs []Route
	for _, pay := range []float64{40, 90, 20, 70, 60} { // 1 h, 10 mi: net = pay - 2
		rs = append(rs, offer("V", 10, 1, pay))
	}
	top, worst := BestAndWorst(rs, s)
	if len(top) != 3 || top[0].Pay != 90 || top[1].Pay != 70 || top[2].Pay != 60 || worst == nil || worst.Pay != 20 {
		t.Errorf("top %v worst %v", top, worst)
	}
	if top, worst := BestAndWorst(rs[:3], s); len(top) != 3 || worst != nil {
		t.Errorf("three offers: top %d worst %v (the worst is already in the top)", len(top), worst)
	}
	if top, worst := BestAndWorst(nil, s); top != nil || worst != nil {
		t.Error("no offers gave something")
	}
}
