// Tests for the parts of the phone core the screen depends on but the other tests do not reach: the lists the
// screen shows, opening a bad folder, and the no-op and error paths. The Kotlin app reads these lists by name.
package tripphone

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestListsTheScreenReads(t *testing.T) {
	var actions, reasons, kinds []string
	for name, c := range map[string]struct {
		src  string
		into *[]string
	}{"actions": {Actions(), &actions}, "reasons": {Reasons(), &reasons}, "kinds": {ExpenseKinds(), &kinds}} {
		if err := json.Unmarshal([]byte(c.src), c.into); err != nil || len(*c.into) == 0 {
			t.Fatalf("%s is not a JSON list of text: %q (%v)", name, c.src, err)
		}
	}
	has := func(list []string, w string) bool {
		for _, s := range list {
			if s == w {
				return true
			}
		}
		return false
	}
	// MainActivity shows fields by these action names and keeps "other" as the catch-all reason.
	for _, w := range []string{"pickup", "delivery", "cancel"} {
		if !has(actions, w) {
			t.Errorf("actions lack %q: %v", w, actions)
		}
	}
	if !has(reasons, "other") || !has(kinds, "other") {
		t.Errorf("reasons %v, kinds %v: both need \"other\"", reasons, kinds)
	}
	// Every action must be one Log accepts.
	a := open(t)
	for _, act := range actions {
		if _, err := a.Log(act, "", "", nan, nan, nan); err != nil {
			t.Errorf("the screen offers %q but Log refuses it: %v", act, err)
		}
	}
}

func TestVehiclesList(t *testing.T) {
	var vs []struct{ Name, Logger string }
	if err := json.Unmarshal([]byte(Vehicles()), &vs); err != nil {
		t.Fatal(err)
	}
	if len(vs) == 0 || vs[0].Name != "Prius v" {
		t.Fatalf("the first car is the default and should be the Prius v: %+v", vs)
	}
	seen := map[string]bool{}
	for _, v := range vs {
		if v.Name == "Other" { // the one car with no logger id: any car without a chip
			if v.Logger != "" {
				t.Errorf("Other has no logger id: %+v", v)
			}
			continue
		}
		if v.Name == "" || v.Logger == "" || seen[v.Name] || seen[v.Logger] {
			t.Errorf("empty or repeated name or logger id: %+v", v)
		}
		seen[v.Name], seen[v.Logger] = true, true
	}
}

func TestOpenFailsOnAFileInPlaceOfAFolder(t *testing.T) {
	f := filepath.Join(t.TempDir(), "afile")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if a, err := Open(f); err == nil {
		a.Close()
		t.Error("opened a database inside a file")
	}
}

func TestNoOpsWithNothingOpen(t *testing.T) {
	a := open(t)
	if err := a.SetVehicle("Miata"); err != nil {
		t.Errorf("SetVehicle with no shift: %v", err)
	}
	if err := a.Undo("no-such-id"); err != nil {
		t.Errorf("Undo of an unknown id: %v", err)
	}
	if err := a.SetLocation("no-such-id", 1, 2); err != nil {
		t.Errorf("SetLocation of an unknown id: %v", err)
	}
	if err := a.SetOdometer("no-such-id", 5); err != nil {
		t.Errorf("SetOdometer of an unknown id: %v", err)
	}
	if get(t, a).Shift != nil {
		t.Error("a no-op started a shift")
	}
}

func TestUpdateEntryUnknownIDIsAnError(t *testing.T) {
	if err := open(t).UpdateEntry("no-such-id", "CVS", 0, 0, ""); err == nil {
		t.Error("updating an entry that does not exist was silent")
	}
}

func TestUpdateEntryClearsVendorAndNote(t *testing.T) {
	a := open(t)
	id, _ := a.Log("pickup", "", "CVS", nan, nan, nan)
	a.UpdateEntry(id, "CVS", 500, 0, "fragile")
	if err := a.UpdateEntry(id, "", 0, 0, ""); err != nil {
		t.Fatal(err)
	}
	e := get(t, a).Entries[0]
	if e.Vendor != "" || e.Note != "" || e.PayCents != 0 {
		t.Errorf("not cleared: %+v", e)
	}
}

func TestSetOdometerSetsAndClears(t *testing.T) {
	a := open(t)
	id, _ := a.Log("pickup", "", "", nan, nan, nan)
	a.SetOdometer(id, 1234.5)
	if o := get(t, a).Entries[0].Odometer; o == nil || *o != 1234.5 {
		t.Fatalf("odometer %v", o)
	}
	a.SetOdometer(id, nan)
	if o := get(t, a).Entries[0].Odometer; o != nil {
		t.Errorf("NaN should clear the odometer, got %v", *o)
	}
}

func TestSetLocationIgnoresAnIncompleteFix(t *testing.T) {
	a := open(t)
	id, _ := a.Log("pickup", "", "", nan, nan, nan)
	a.SetLocation(id, 38.9, nan)
	if get(t, a).Entries[0].HasLocation {
		t.Error("half a position was stored")
	}
}

func TestBestSpelling(t *testing.T) {
	for _, c := range []struct {
		name string
		in   map[string]int
		want string
	}{
		{"most used wins", map[string]int{"cvs": 5, "CVS": 2}, "cvs"},
		{"a tie prefers not all lower case", map[string]int{"cvs": 2, "CVS": 2}, "CVS"},
		{"a tie of the same kind sorts first", map[string]int{"Wawa": 1, "WaWa": 1}, "WaWa"},
		{"one spelling", map[string]int{"Giant": 3}, "Giant"},
		{"none", map[string]int{}, ""},
	} {
		if got := bestSpelling(c.in); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestUndoKeepsTheShiftWhileEntriesRemain(t *testing.T) {
	a := open(t)
	first, _ := a.Log("pickup", "", "", nan, nan, nan)
	a.Log("delivery", "", "", nan, nan, nan)
	if err := a.Undo(first); err != nil {
		t.Fatal(err)
	}
	st := get(t, a)
	if st.Shift == nil || len(st.Entries) != 1 || st.Entries[0].Action != "delivery" {
		t.Errorf("%+v", st)
	}
}
