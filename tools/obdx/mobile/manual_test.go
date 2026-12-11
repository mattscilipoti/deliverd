package mobile

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A vehicle added by hand has no VIN, its own folder, and the dialect the person chose; two of one model stay apart.
func TestAddManualVehicles(t *testing.T) {
	dir := t.TempDir()
	out, err := AddManual(dir, "mazda-nc", " Miata ", 2012)
	if err != nil {
		t.Fatal(err)
	}
	var a Vehicle
	json.Unmarshal([]byte(out), &a)
	if a.ID != "manual-1" || !a.Manual || a.VIN != "" || a.Folder != "db-manual-1" || a.Dialect != "mazda-nc" || a.Nickname != "Miata" || a.Name != "2012 Mazda MX-5 Miata (NC) Grand Touring" {
		t.Fatalf("%+v", a)
	}
	out, _ = AddManual(dir, "mazda-nc", "Friend's Miata", 0)
	var b Vehicle
	json.Unmarshal([]byte(out), &b)
	if b.ID != "manual-2" || b.Folder != "db-manual-2" {
		t.Fatalf("%+v", b)
	}
	for _, bad := range []struct {
		d, n string
		y    int
	}{{"mazda-nc", "  ", 0}, {"", "x", 0}, {"delorean", "x", 0}, {"mazda-nc", "x", 1850}} {
		if _, err := AddManual(dir, bad.d, bad.n, bad.y); err == nil {
			t.Errorf("%+v should be refused", bad)
		}
	}
	if got, err := VehicleByID(dir, "manual-2"); err != nil || !strings.Contains(got, "db-manual-2") {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := VehicleByID(dir, "manual-9"); err == nil {
		t.Fatal("unknown id must fail")
	}
}

// Re-matching, folder migration and the VIN-keyed calls must leave a vehicle with no VIN alone.
func TestManualVehicleSurvivesTheVinKeyedCalls(t *testing.T) {
	dir := t.TempDir()
	AddManual(dir, "generic-obd2", "Mystery", 0)
	if say, err := Rematch(dir); err != nil || say != "" {
		t.Fatalf("%q %v", say, err)
	}
	if say, err := MigrateFolders(dir); err != nil || say != "" {
		t.Fatalf("%q %v", say, err)
	}
	if err := SetNickname(dir, "", "x"); err == nil {
		t.Fatal("an empty VIN must not match the manual vehicle")
	}
	if err := ConfirmMigration(dir, ""); err == nil {
		t.Fatal("an empty VIN must not match the manual vehicle")
	}
	vs, _ := loadGarage(dir)
	if len(vs) != 1 || vs[0].Dialect != "generic-obd2" || !vs[0].Manual || vs[0].Nickname != "Mystery" {
		t.Fatalf("%+v", vs)
	}
}

// An old garage.json (no id, no manual flag) gets its ids from its VINs.
func TestOldEntriesGetAnIDFromTheirVIN(t *testing.T) {
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "garage.json"), `[{"vin":"JM1NC2PF4C0221379","dialect":"mazda-nc","name":"x","year":2012,"folder":"db-221379","first_seen":"a","last_seen":"a","matched":true}]`)
	vs, _ := loadGarage(dir)
	if vs[0].ID != "JM1NC2PF4C0221379" || vs[0].Manual {
		t.Fatalf("%+v", vs[0])
	}
}

// A VIN read later is attached; the data folder stays, the vehicle is then matched from the VIN, and a VIN already in the garage is refused.
func TestAttachVIN(t *testing.T) {
	dir := t.TempDir()
	AddManual(dir, "generic-obd2", "Elantra", 2014)
	AddManual(dir, "mazda-nc", "Miata", 2012)
	register(dir, "JM1NC2PF9C0000001", true, 2012, time.Now())
	if err := AttachVIN(dir, "manual-1", "5NPDH4AE8EH545238"); err != nil {
		t.Fatal(err)
	}
	vs, _ := loadGarage(dir)
	v := vs[0]
	if v.Manual || v.VIN != "5NPDH4AE8EH545238" || v.Folder != "db-manual-1" || v.Dialect != "hyundai-elantra" || v.ID != "manual-1" {
		t.Fatalf("%+v", v)
	}
	if err := AttachVIN(dir, "manual-2", "JM1NC2PF9C0000001"); err == nil {
		t.Fatal("a VIN already in the garage must be refused")
	}
	if err := AttachVIN(dir, "manual-1", "JM1NC2PF9C0000002"); err == nil {
		t.Fatal("a vehicle that has a VIN cannot be given another")
	}
	if err := AttachVIN(dir, "manual-2", "short"); err == nil {
		t.Fatal("not a VIN")
	}
}
