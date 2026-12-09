package sampling

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	p := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(p, []byte(body), 0o644)
	return p
}

func TestDefaultPlanIsValidAndMatchesTheAgreement(t *testing.T) {
	p := Default()
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if p.Fast.IntervalS != 1 || len(p.Fast.Channels) != 5 || p.Slow.IntervalS != 30 || len(p.Slow.Channels) != 12 {
		t.Errorf("default plan changed: %+v", p)
	}
	rate, pct := p.Budget()
	if rate < 5.39 || rate > 5.41 || pct < 50 || pct > 52 {
		t.Errorf("budget %.2f req/s = %.0f%%, want about 5.4 and 51%%", rate, pct)
	}
	if Verdict(pct) != "comfortable" {
		t.Error("at the measured adapter speed the default plan is comfortable")
	}
}

func TestEveryDefaultChannelExists(t *testing.T) {
	p := Default()
	for _, g := range []Group{p.Fast, p.Slow, p.Session} {
		for _, n := range g.Channels {
			if _, ok := Lookup(n); !ok {
				t.Errorf("default channel %q is not in the registry", n)
			}
		}
	}
}

func TestUnverifiedBlocksAreRawOnly(t *testing.T) {
	for _, c := range Registry {
		if c.Kind == KindBlock && (c.Verified || c.Decode != "raw only") {
			t.Errorf("%s: unverified blocks must be raw only", c.Name)
		}
		if c.Kind == KindPID && !strings.HasPrefix(c.Request, "01") {
			t.Errorf("%s: PID requests must be service 01, got %s", c.Name, c.Request)
		}
	}
}

func TestLoadFromPartialOverride(t *testing.T) {
	p, err := LoadFrom(write(t, `{"temp_unit":"C","sampling":{"slow":{"interval_s":20},"fast":{"channels":["coolant","rpm"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if p.Slow.IntervalS != 20 || len(p.Slow.Channels) != 12 {
		t.Errorf("slow: interval should change, channels stay: %+v", p.Slow)
	}
	if p.Fast.IntervalS != 1 || len(p.Fast.Channels) != 2 {
		t.Errorf("fast: channels replaced, interval kept: %+v", p.Fast)
	}
}

func TestLoadFromDefaultsAndErrors(t *testing.T) {
	if p, err := LoadFrom(filepath.Join(t.TempDir(), "none.json")); err != nil || len(p.Fast.Channels) != 5 {
		t.Errorf("missing file: %v %v", p, err)
	}
	if _, err := LoadFrom(write(t, `{"temp_unit":"F"}`)); err != nil {
		t.Errorf("no sampling section is fine: %v", err)
	}
	cases := map[string]string{
		"unknown channel":   `{"sampling":{"fast":{"channels":["coolnat"]}}}`,
		"in both":           `{"sampling":{"slow":{"channels":["coolant"]}}}`,
		"below the minimum": `{"sampling":{"fast":{"interval_s":0.1}}}`,
		"cannot be sampled": `{"sampling":{"fast":{"channels":["odometer"]}}}`,
		"invalid character": `not json`,
	}
	for want, body := range cases {
		p, err := LoadFrom(write(t, body))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v", want, err)
		}
		if len(p.Fast.Channels) != 5 {
			t.Errorf("%q: a bad config must fall back to the defaults", want)
		}
	}
}

func TestEmptyChannelListTurnsACategoryOff(t *testing.T) {
	p, err := LoadFrom(write(t, `{"sampling":{"slow":{"channels":[]}}}`))
	if err != nil || len(p.Slow.Channels) != 0 {
		t.Fatalf("empty list should switch the slow category off: %v %v", p.Slow, err)
	}
	if _, pct := p.Budget(); pct > 85 {
		t.Errorf("fast only should be about 82%%, got %.0f%%", pct)
	}
}

func TestDerivedChannelsAreVerifiedButNeverRequested(t *testing.T) {
	n := 0
	for _, c := range Registry {
		if c.Kind != KindDerived {
			continue
		}
		n++
		if !c.Verified || c.Request != "" || c.Decode == "" || c.Decode == "raw only" {
			t.Errorf("%s: a derived channel is verified, has a decoding and no request: %+v", c.Name, c)
		}
	}
	if n != 5 {
		t.Errorf("derived channels = %d, want 5", n)
	}
	if _, err := LoadFrom(write(t, `{"sampling":{"slow":{"channels":["mg1_inv"]}}}`)); err == nil || !strings.Contains(err.Error(), "cannot be sampled") {
		t.Errorf("a derived channel in a plan must be refused: %v", err)
	}
}

func TestPlanHas(t *testing.T) {
	p := Default()
	if !p.Has("odometer") || !p.Has("coolant") || !p.Has("dtc_stored") || p.Has("maf") || p.Has("no_such") {
		t.Errorf("Has on the default plan: odometer %v coolant %v dtc %v maf %v", p.Has("odometer"), p.Has("coolant"), p.Has("dtc_stored"), p.Has("maf"))
	}
}
