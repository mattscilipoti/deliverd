package dialect

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"obdx/decode"
	"obdx/sampling"
)

func TestPriusVIsUnchanged(t *testing.T) {
	p, err := Get("prius-v")
	if err != nil || p.ID != "prius-v" {
		t.Fatalf("Get(prius-v) = %v, %v", p.ID, err)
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

// A 2012 and a 2013 Prius v read OBD the same way as far as is known, so they are one dialect; the year belongs to the vehicle.
func TestPriusVYearsShareOneDialect(t *testing.T) {
	for _, y := range []int{2012, 2013, 2014} {
		if got := ForVIN("JTDZN3EU0C3000001", y); got != "prius-v" {
			t.Errorf("year %d: %q", y, got)
		}
	}
	if _, err := Get("prius-v-2012"); err == nil {
		t.Error("prius-v-2012 is gone: a model year is not a dialect")
	}
	if _, err := Get("prius-v-used"); err == nil {
		t.Error("prius-v-used is gone: a car being looked at is a vehicle, not a dialect")
	}
}

// A dialect is a group, not a vehicle: no year or trim in its name, no purchase or ownership in its note.
func TestDialectsHoldNoVehicleFacts(t *testing.T) {
	year := regexp.MustCompile(`\b(19|20)\d\d\b`)
	for _, id := range IDs() {
		d, _ := Get(id)
		if year.MatchString(d.Name) {
			t.Errorf("%s: the name %q has a year (that is the vehicle's)", id, d.Name)
		}
		for _, w := range []string{"bought", "used car", "your own", "my "} {
			if strings.Contains(strings.ToLower(d.Note), w) {
				t.Errorf("%s: the note says %q (a fact about one vehicle)", id, w)
			}
		}
	}
}

// The claim of a check is for the model years it was made on; another year (or an unknown one) is not verified.
func TestVerificationIsForTheYearsChecked(t *testing.T) {
	p, _ := Get("prius-v")
	if got := p.Verified.For(2013); got.Level != FullyVerified {
		t.Errorf("2013: %+v", got)
	}
	got := p.Verified.For(2012)
	if got.Level != Unverified || !strings.Contains(got.NotChecked, "model year 2012") || !strings.Contains(got.NotChecked, "2013") {
		t.Errorf("2012: %+v", got)
	}
	if p.Verified.For(0).Level != Unverified {
		t.Error("an unknown year is not verified")
	}
	// A dialect checked on nothing, or not tied to a year, is the same for every year.
	g, _ := Get(Generic)
	if !reflect.DeepEqual(g.Verified.For(1999), g.Verified) {
		t.Error("the generic dialect has no years: the same for every year")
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

// The VIN table lives here: the longest prefix wins, an unknown VIN fits none (the caller uses Generic), and any model year of a family
// that has no dialect of its own for it falls to the family's.
func TestForVIN(t *testing.T) {
	cases := []struct {
		vin  string
		year int
		want string
	}{
		{"JTDZN3EU0D3000001", 2013, "prius-v"},
		{"JTDZN3EU0C3000001", 2012, "prius-v"},
		{"JTDZN3EU0E3000001", 2014, "prius-v"},
		{"JM1NC25F0C0000001", 2012, "mazda-nc"},
		{"5NPDH4AE8EH000001", 2014, "hyundai-elantra"},
		{"KL4CJGSB3JB000001", 2018, "buick-encore"},
		{"JM1BL1VF9B1000001", 2011, "mazda-3"},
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

// There is no default dialect: a blank ID is an error, so nothing is recorded under a dialect nobody chose.
func TestBlankDialectIsAnError(t *testing.T) {
	if _, err := Get(""); err == nil {
		t.Error("Get(\"\") must fail")
	}
}

// The odometer source says the same as the plan: a dialect that reads the odometer names where from, and one without a source leaves it out.
func TestOdometerSourceMatchesThePlan(t *testing.T) {
	for _, id := range IDs() {
		d, _ := Get(id)
		if (d.Odometer != "") != d.Plan().Has("odometer") {
			t.Errorf("%s: Odometer %q but the plan reads the odometer = %v", id, d.Odometer, d.Plan().Has("odometer"))
		}
	}
}

// Every dialect says how far it has been checked, and never claims more than it can show: a partly verified one names what was checked
// and what was not, a fully verified one names what was checked, and an unverified one says what is not known.
func TestEveryDialectStatesWhatIsVerified(t *testing.T) {
	for _, id := range IDs() {
		d, _ := Get(id)
		v := d.Verified
		switch v.Level {
		case FullyVerified:
			if v.Checked == "" {
				t.Errorf("%s: verified, but says nothing about what was checked", id)
			}
		case Partly:
			if v.Checked == "" || v.NotChecked == "" {
				t.Errorf("%s: partly verified must say what was and was not checked: %+v", id, v)
			}
		case Unverified:
			if v.NotChecked == "" || v.Checked != "" {
				t.Errorf("%s: unverified must say what is not known and claim nothing checked: %+v", id, v)
			}
		default:
			t.Errorf("%s: no verification level", id)
		}
	}
}

func TestVerificationText(t *testing.T) {
	d, _ := Get("mazda-nc")
	got := d.Verified.Text()
	if !strings.HasPrefix(got, "partly verified: checked ") || !strings.Contains(got, "not checked: ") {
		t.Errorf("text = %q", got)
	}
	if u, _ := Get(Generic); u.Verified.Text() == "" || !strings.HasPrefix(u.Verified.Text(), "not verified") {
		t.Errorf("generic = %q", u.Verified.Text())
	}
}

// The 2018 Encore advertises mass air flow (0110), manifold pressure and distance since codes cleared: its plan keeps all three, unlike the Elantra's.
func TestEncorePlanKeepsMAF(t *testing.T) {
	p, _ := Get("buick-encore")
	for _, n := range []string{"maf", "map", "dist_cleared", "ambient_ecu"} {
		if !p.Plan().Has(n) {
			t.Errorf("the Encore plan lost %s, which the car answers", n)
		}
	}
}
