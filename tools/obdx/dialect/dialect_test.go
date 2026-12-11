package dialect

import (
	"reflect"
	"testing"

	"obdx/decode"
	"obdx/sampling"
)

func TestDefaultIsPriusAndUnchanged(t *testing.T) {
	p, err := Get("")
	if err != nil || p.ID != "prius-v" {
		t.Fatalf("Get(\"\") = %v, %v", p.ID, err)
	}
	if !reflect.DeepEqual(p.Plan(), sampling.Default()) {
		t.Error("the Prius profile must give exactly the default plan")
	}
	if !reflect.DeepEqual(p.Init, []string{"ATZ", "ATE0", "ATL0", "ATH1", "ATSP6"}) || p.VoltsLow != 12.25 || p.VoltsHigh != 13.5 {
		t.Errorf("Prius start-up or thresholds changed: %v %v %v", p.Init, p.VoltsLow, p.VoltsHigh)
	}
}

func TestEveryPlanIsValidAndDecodable(t *testing.T) {
	for _, id := range IDs() {
		p, _ := Get(id)
		plan := p.Plan()
		if err := plan.Validate(); err != nil {
			t.Errorf("%s: %v", id, err)
		}
		if _, pct := plan.Budget(); pct > 70 {
			t.Errorf("%s: plan uses %.0f%% of the adapter", id, pct)
		}
		for _, g := range []sampling.Group{plan.Fast, plan.Slow, plan.Session} {
			for _, n := range g.Channels {
				if c, _ := sampling.Lookup(n); c.Kind == sampling.KindPID {
					if _, ok := decode.For(n); !ok {
						t.Errorf("%s: %s has no decoder", id, n)
					}
				}
			}
		}
	}
}

func TestGasProfilesHaveNoHybridChannels(t *testing.T) {
	for _, id := range []string{"mazda-nc", "buick-encore", "hyundai-elantra"} {
		p, _ := Get(id)
		if p.Powertrain != Gas {
			t.Errorf("%s: powertrain %s", id, p.Powertrain)
		}
		plan := p.Plan()
		for _, g := range []sampling.Group{plan.Fast, plan.Slow, plan.Session} {
			for _, n := range g.Channels {
				c, _ := sampling.Lookup(n)
				if c.Header == "7E2" || c.Kind == sampling.KindBlock || n == "odometer" {
					t.Errorf("%s: %s is a Prius-only channel", id, n)
				}
			}
		}
	}
}

func TestUnknownProfile(t *testing.T) {
	if _, err := Get("delorean"); err == nil {
		t.Error("expected an error")
	}
}

// A year's profile inherits its family's start-up and plan, so a fix to the family reaches every year; it is a car of
// its own (own database folder, id and year).
func TestPriusV2012InheritsTheFamily(t *testing.T) {
	base, _ := Get("prius-v")
	y12, err := Get("prius-v-2012")
	if err != nil {
		t.Fatal(err)
	}
	if y12.Family != base.Family || y12.Year != 2012 || base.Year != 2013 || y12.ID == base.ID {
		t.Errorf("family/year: %+v vs %+v", y12, base)
	}
	if !reflect.DeepEqual(y12.Plan(), base.Plan()) || !reflect.DeepEqual(y12.Init, base.Init) || y12.VoltsLow != base.VoltsLow || y12.VoltsHigh != base.VoltsHigh || y12.Powertrain != Hybrid {
		t.Error("the 2012 must inherit the family's plan, start-up and thresholds")
	}
}

// The Elantra advertises no 0110 (mass air flow); asking for it would only record misses.
func TestElantraPlanHasNoMAF(t *testing.T) {
	p, _ := Get("hyundai-elantra")
	if p.Plan().Has("maf") {
		t.Error("the Elantra plan must not read maf")
	}
	if !p.Plan().Has("map") || !p.Plan().Has("ambient_ecu") || !p.Plan().Has("dist_cleared") {
		t.Error("the Elantra plan lost a channel it answers")
	}
}

// Two profiles with one id made Get return the first and hid the second (the Elantra was added twice by two sessions).
func TestProfileIDsAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range all {
		if seen[p.ID] {
			t.Errorf("profile id %q is used twice", p.ID)
		}
		seen[p.ID] = true
	}
}

// The VIN table lives here: a year's own dialect wins over its family's, an unknown VIN fits none (the caller uses Generic),
// and a Prius v of another year falls to the family's dialect.
func TestForVIN(t *testing.T) {
	cases := []struct {
		vin  string
		year int
		want string
	}{
		{"JTDZN3EU0D3000001", 2013, "prius-v"},
		{"JTDZN3EU0C3000001", 2012, "prius-v-2012"},
		{"JTDZN3EU0E3000001", 2014, "prius-v"},
		{"JM1NC25F0C0000001", 2012, "mazda-nc"},
		{"5NPDH4AE8EH000001", 2014, "hyundai-elantra"},
		{"1HGCM82633A000001", 2003, ""},
	}
	for _, c := range cases {
		if got := ForVIN(c.vin, c.year); got != c.want {
			t.Errorf("ForVIN(%s, %d) = %q, want %q", c.vin, c.year, got, c.want)
		}
	}
}

// The label says which dialect and which state of it; it moves when anything that decides what is recorded moves.
func TestFingerprintMovesWithThePlanAndOnlyThen(t *testing.T) {
	a, _ := Get("mazda-nc")
	b, _ := Get("mazda-nc")
	if a.Fingerprint() != b.Fingerprint() || len(a.Fingerprint()) != 8 || a.Label() != "mazda-nc "+a.Fingerprint() {
		t.Fatalf("not stable: %q %q", a.Label(), b.Label())
	}
	c := a
	c.Plan = func() sampling.Plan { p := a.Plan(); p.Fast.IntervalS = 2; return p }
	if c.Fingerprint() == a.Fingerprint() {
		t.Error("a changed plan must change the fingerprint")
	}
	d := a
	d.VoltsHigh = 13.8
	if d.Fingerprint() == a.Fingerprint() {
		t.Error("a changed threshold must change the fingerprint")
	}
	e := a
	e.Name, e.Note = "renamed", "other words"
	if e.Fingerprint() != a.Fingerprint() {
		t.Error("a name or note change must not change the fingerprint")
	}
	m, _ := Get("hyundai-elantra")
	if m.Fingerprint() == a.Fingerprint() {
		t.Error("different dialects should differ (the Elantra has no maf)")
	}
}
