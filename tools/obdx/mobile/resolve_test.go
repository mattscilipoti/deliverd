package mobile

import (
	"encoding/json"
	"testing"
	"time"
)

func resolved(t *testing.T, dir, key string, tr Transport) Resolved {
	t.Helper()
	out, err := Resolve(dir, key, tr)
	if err != nil {
		t.Fatal(err)
	}
	var r Resolved
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// Reading the VIN gives the vehicle, its dialect, its folder and a name, and says it was not chosen by hand.
func TestResolveAutoReadsTheVIN(t *testing.T) {
	r := resolved(t, t.TempDir(), "auto", vinTransport{"5NPDH4AE8EH545238"})
	if r.ID != "5NPDH4AE8EH545238" || r.Dialect != "hyundai-elantra" || r.Folder != "db-545238" || r.ByHand || r.Display != r.Name || r.Display == "" {
		t.Fatalf("auto: %+v", r)
	}
	if again := resolved(t, t.TempDir(), "", vinTransport{"5NPDH4AE8EH545238"}); again.ByHand {
		t.Fatalf("a blank key means auto: %+v", again)
	}
}

// A vehicle chosen from the garage needs no transport, is marked by hand, and shows its nickname.
func TestResolveByIDUsesTheGarageAndNeedsNoCar(t *testing.T) {
	dir := t.TempDir()
	v, err := register(dir, "5NPDH4AE8EH545238", true, 2014, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := SetNickname(dir, v.ID, "Elly"); err != nil {
		t.Fatal(err)
	}
	r := resolved(t, dir, v.ID, nil)
	if !r.ByHand || r.Display != "Elly" || r.Dialect != "hyundai-elantra" || r.Folder != "db-545238" {
		t.Fatalf("by id: %+v", r)
	}
}

// A vehicle with no matching dialect records on the generic dialect, whichever way it was found.
func TestResolveUnmatchedVehicleIsGenericByIDToo(t *testing.T) {
	dir := t.TempDir()
	v, _ := register(dir, "1HGCR2F3XEA123456", true, 2014, time.Now())
	if r := resolved(t, dir, v.ID, nil); r.Dialect != "generic-obd2" {
		t.Fatalf("by id: %+v", r)
	}
}

func TestResolveFailures(t *testing.T) {
	if _, err := Resolve(t.TempDir(), "no-such-vehicle", nil); err == nil {
		t.Fatal("an id that is not in the garage must fail")
	}
	if _, err := Resolve(t.TempDir(), "auto", nil); err == nil {
		t.Fatal("auto without a transport must fail")
	}
}
