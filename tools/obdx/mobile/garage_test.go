package mobile

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRegisterAdoptsOldFolderOnce(t *testing.T) {
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "db-mazda-nc"), 0o755)
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	a, err := register(dir, "JM1NC2PF4C0221379", true, 2012, now)
	if err != nil || a.Profile != "mazda-nc" || a.Folder != "db-mazda-nc" || !a.Matched {
		t.Fatalf("first Miata: %+v %v", a, err)
	}
	// a second Miata must not share the first one's data
	b, _ := register(dir, "JM1NC2PF9C0000001", true, 2012, now)
	if b.Folder == "db-mazda-nc" || b.Folder != "db-000001" || b.Profile != "mazda-nc" {
		t.Fatalf("second Miata: %+v", b)
	}
	// seeing the first again keeps its folder and moves last seen
	again, _ := register(dir, "JM1NC2PF4C0221379", true, 2012, now.Add(time.Hour))
	if again.Folder != "db-mazda-nc" || again.LastSeen == again.FirstSeen {
		t.Fatalf("again: %+v", again)
	}
	if cars, _ := loadGarage(dir); len(cars) != 2 {
		t.Fatalf("garage has %d cars", len(cars))
	}
}

func TestPriusYearsAndUnknown(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	c, _ := register(dir, "JTDZN3EU0C3123456", true, 2012, now)
	if c.Profile != "prius-v-2012" {
		t.Fatalf("2012: %+v", c)
	}
	d, _ := register(dir, "JTDZN3EU0D3123456", true, 2013, now)
	if d.Profile != "prius-v" {
		t.Fatalf("2013: %+v", d)
	}
	u, _ := register(dir, "1HGCM82633A004352", true, 2003, now)
	if u.Matched || u.Profile != "" || u.Folder != "db-004352" {
		t.Fatalf("unknown: %+v", u)
	}
	if err := SetNickname(dir, u.VIN, " Civic "); err != nil {
		t.Fatal(err)
	}
	cars, _ := loadGarage(dir)
	if cars[2].Nickname != "Civic" {
		t.Fatalf("%+v", cars[2])
	}
}
