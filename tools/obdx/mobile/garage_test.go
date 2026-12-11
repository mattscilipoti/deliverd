package mobile

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"obdx/dialect"
)

// A new vehicle always gets its own folder, db-<last 6 of the VIN>; data in an old folder of its dialect is COPIED onto it
// and the old folder is kept, and a second vehicle of the same dialect gets no old data.
func TestRegisterCopiesOldFolderOnce(t *testing.T) {
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "db-mazda-nc", "obdx-2026-12.db"), "miata readings")
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	a, err := register(dir, "JM1NC2PF4C0221379", true, 2012, now)
	if err != nil || a.Dialect != "mazda-nc" || a.Folder != "db-221379" || a.LegacyFolder != "db-mazda-nc" || !a.Matched {
		t.Fatalf("first Miata: %+v %v", a, err)
	}
	if got := getFile(t, filepath.Join(dir, "db-221379", "obdx-2026-12.db")); got != "miata readings" {
		t.Fatalf("the copy holds %q", got)
	}
	if got := getFile(t, filepath.Join(dir, "db-mazda-nc", "obdx-2026-12.db")); got != "miata readings" {
		t.Fatalf("the old folder must stay until confirmed: %q", got)
	}
	// a second Miata must not get the first one's data
	b, _ := register(dir, "JM1NC2PF9C0000001", true, 2012, now)
	if b.Folder != "db-000001" || b.LegacyFolder != "" || countFiles(filepath.Join(dir, "db-000001")) != 0 {
		t.Fatalf("second Miata: %+v", b)
	}
	// seeing the first again keeps its folder and moves last seen
	again, _ := register(dir, "JM1NC2PF4C0221379", true, 2012, now.Add(time.Hour))
	if again.Folder != "db-221379" || again.LastSeen == again.FirstSeen {
		t.Fatalf("again: %+v", again)
	}
	if vs, _ := loadGarage(dir); len(vs) != 2 {
		t.Fatalf("garage has %d vehicles", len(vs))
	}
}

// Two vehicles of one dialect: the old folder is not given to either when the second is already known (it could be either's data).
func TestOldFolderIsNotClaimedWhenAnotherVehicleSharesTheDialect(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	register(dir, "JM1NC2PF9C0000001", true, 2012, now) // no old folder yet
	putFile(t, filepath.Join(dir, "db-mazda-nc", "obdx-2026-12.db"), "whose?")
	b, _ := register(dir, "JM1NC2PF4C0221379", true, 2012, now)
	if b.LegacyFolder != "" || countFiles(filepath.Join(dir, b.Folder)) != 0 {
		t.Fatalf("the old folder must stay unclaimed: %+v", b)
	}
}

// A vehicle recorded before this change keeps its old folder name in garage.json: MigrateFolders copies it, ConfirmMigration then
// removes the old one, and the old folder is never removed while it is the one in use.
func TestMigrateFoldersThenConfirm(t *testing.T) {
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "db", "obdx-2026-11.db"), "prius readings")
	putFile(t, filepath.Join(dir, "garage.json"), `[{"vin":"JTDZN3EU0D3123456","profile":"prius-v","name":"2013 Toyota Prius v","nickname":"","year":2013,"folder":"db","check_ok":true,"first_seen":"2026-12-01T00:00:00Z","last_seen":"2026-12-01T00:00:00Z","matched":true}]`)
	vs, _ := loadGarage(dir)
	if vs[0].Dialect != "prius-v" || vs[0].OldProfile != "" {
		t.Fatalf("the old \"profile\" key must be read as the dialect: %+v", vs[0])
	}
	say, err := MigrateFolders(dir)
	if err != nil || !strings.Contains(say, "db-123456") {
		t.Fatalf("%q %v", say, err)
	}
	vs, _ = loadGarage(dir)
	if vs[0].Folder != "db-123456" || vs[0].LegacyFolder != "db" || getFile(t, filepath.Join(dir, "db-123456", "obdx-2026-11.db")) != "prius readings" {
		t.Fatalf("%+v", vs[0])
	}
	if again, _ := MigrateFolders(dir); again != "" {
		t.Fatalf("a second pass must change nothing: %q", again)
	}
	if err := ConfirmMigration(dir, "JTDZN3EU0D3123456"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "db")); !os.IsNotExist(err) {
		t.Fatal("the old folder should be gone after confirming")
	}
	if vs, _ = loadGarage(dir); vs[0].LegacyFolder != "" || countFiles(filepath.Join(dir, "db-123456")) != 1 {
		t.Fatalf("%+v", vs[0])
	}
	if err := ConfirmMigration(dir, "JTDZN3EU0D3123456"); err == nil {
		t.Fatal("nothing is kept now: expected an error")
	}
}

// A copy never lands on a folder that already holds data, and the old folder stays the vehicle's.
func TestMigrateRefusesToCopyOntoData(t *testing.T) {
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "db", "a.db"), "old")
	putFile(t, filepath.Join(dir, "db-123456", "b.db"), "already here")
	putFile(t, filepath.Join(dir, "garage.json"), `[{"vin":"JTDZN3EU0D3123456","dialect":"prius-v","name":"x","year":2013,"folder":"db","first_seen":"a","last_seen":"a","matched":true}]`)
	say, _ := MigrateFolders(dir)
	if !strings.Contains(say, "not copied") {
		t.Fatalf("%q", say)
	}
	vs, _ := loadGarage(dir)
	if vs[0].Folder != "db" || getFile(t, filepath.Join(dir, "db-123456", "b.db")) != "already here" {
		t.Fatalf("%+v", vs[0])
	}
}

// A copy the person already deleted in Databases is no longer waiting for confirmation.
func TestDeletedLegacyCopyIsForgotten(t *testing.T) {
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "garage.json"), `[{"vin":"JTDZN3EU0D3123456","dialect":"prius-v","name":"x","year":2013,"folder":"db-123456","legacy_folder":"db","first_seen":"a","last_seen":"a","matched":true}]`)
	if vs, _ := loadGarage(dir); vs[0].LegacyFolder != "" {
		t.Fatalf("%+v", vs[0])
	}
}

func putFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func getFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPriusYearsAndUnknown(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	c, _ := register(dir, "JTDZN3EU0C3123456", true, 2012, now)
	if c.Dialect != "prius-v" || c.Name != "2012 Toyota Prius v" {
		t.Fatalf("2012: %+v", c) // one dialect for both years; the year is in the vehicle's name
	}
	d, _ := register(dir, "JTDZN3EU0D3123456", true, 2013, now)
	if d.Dialect != "prius-v" || d.Name != "2013 Toyota Prius v" {
		t.Fatalf("2013: %+v", d)
	}
	u, _ := register(dir, "1HGCM82633A004352", true, 2003, now)
	if u.Matched || u.Dialect != "" || u.Folder != "db-004352" {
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

// vinLink answers the VIN request with a fixed VIN (as a car on 11-bit CAN does) and nothing else.
type vinLink struct{ vin string }

func (l vinLink) Send(cmd string, _ int64) (string, error) {
	if cmd != "0902" {
		return "OK", nil
	}
	var sb strings.Builder
	b := append([]byte{0x49, 0x02, 0x01}, l.vin...)
	frames := [][]byte{append([]byte{0x10, byte(len(b))}, b[:6]...)}
	for i, n := 6, 0x21; i < len(b); i, n = i+7, n+1 {
		end := i + 7
		if end > len(b) {
			end = len(b)
		}
		frames = append(frames, append([]byte{byte(n)}, b[i:end]...))
	}
	for _, f := range frames {
		sb.WriteString("7E8")
		for _, x := range f {
			sb.WriteString(fmt.Sprintf(" %02X", x))
		}
		sb.WriteString(" \n")
	}
	return sb.String(), nil
}
func (l vinLink) Listen(int64) (string, error) { return "", nil }

type vinTransport struct{ vin string }

func (t vinTransport) Connect() (Link, error) { return vinLink{t.vin}, nil }

// A car with no dialect is recorded on the generic dialect, never on the default (the Prius).
func TestIdentifyUnknownCarIsGenericNotPrius(t *testing.T) {
	dir := t.TempDir()
	out, err := Resolve(dir, "auto", vinTransport{"1HGCR2F3XEA123456"}) // a 2014 Honda: no dialect for it
	if err != nil {
		t.Fatal(err)
	}
	var c Vehicle
	if err := json.Unmarshal([]byte(out), &c); err != nil {
		t.Fatal(err)
	}
	if c.Dialect != dialect.Generic || c.Matched || c.Year != 2014 || c.Folder != "db-123456" || !strings.Contains(c.Name, "Unknown") {
		t.Fatalf("unknown car: %+v", c)
	}
	cars, _ := loadGarage(dir)
	if cars[0].Dialect != "" {
		t.Fatalf("the garage file must keep no dialect, so a later dialect takes over: %+v", cars[0])
	}
	p, _ := dialect.Get(c.Dialect)
	if p.Plan().Has("odometer") || p.Plan().Has("hv_soc") {
		t.Fatalf("the generic plan must not read hybrid or odometer channels")
	}
}

// The Elantra's VIN (the serial digits here are made up) finds its dialect and its year.
func TestIdentifyElantra(t *testing.T) {
	out, err := Resolve(t.TempDir(), "auto", vinTransport{"5NPDH4AE8EH000000"})
	if err != nil {
		t.Fatal(err)
	}
	var c Vehicle
	if err := json.Unmarshal([]byte(out), &c); err != nil {
		t.Fatal(err)
	}
	if c.Dialect != "hyundai-elantra" || !c.Matched || c.Year != 2014 {
		t.Fatalf("elantra: %+v", c)
	}
}

func TestSaveDecodedNamesAnUnknownCarButNotADialectCar(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	u, _ := register(dir, "1HGCM82633A004352", true, 2003, now)
	if !strings.Contains(u.Name, "Unknown") {
		t.Fatalf("%+v", u)
	}
	body := `{"Results":[{"Make":"HONDA","Model":"Accord","ModelYear":"2003","DisplacementL":"2.4","FuelTypePrimary":"Gasoline"}]}`
	out, err := SaveDecoded(dir, u.VIN, body)
	if err != nil {
		t.Fatal(err)
	}
	var c Vehicle
	json.Unmarshal([]byte(out), &c)
	if c.Name != "2003 Honda Accord" || c.Decoded == nil || c.Decoded.Engine != "2.4 L gasoline" || c.Dialect != "" {
		t.Fatalf("%+v", c)
	}
	// a car with a dialect keeps the dialect's name and dialect
	p, _ := register(dir, "JTDZN3EU0D3123456", true, 2013, now)
	out, _ = SaveDecoded(dir, p.VIN, `{"Results":[{"Make":"TOYOTA","Model":"Prius v","ModelYear":"2013"}]}`)
	json.Unmarshal([]byte(out), &c)
	if c.Name != p.Name || c.Dialect != "prius-v" || c.Decoded == nil {
		t.Fatalf("%+v", c)
	}
	if _, err := SaveDecoded(dir, "NOPE", body); err == nil {
		t.Fatal("unknown VIN must fail")
	}
	if u, err := LookupURL("1HGCM82633A004352"); err != nil || strings.Contains(u, "123456") {
		t.Fatalf("the URL must not carry the individual part: %q %v", u, err)
	}
}

// The 2013 Prius v's data is in db-prius-v (not db) on the phone: it is the old folder that vehicle takes a copy of.
func TestPriusOldFolderIsDbDashPriusV(t *testing.T) {
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "db-prius-v", "obdx-2026-11.db"), "prius")
	v, _ := register(dir, "JTDZN3EU0D3123456", true, 2013, time.Now())
	if v.Folder != "db-123456" || v.LegacyFolder != "db-prius-v" || getFile(t, filepath.Join(dir, "db-123456", "obdx-2026-11.db")) != "prius" {
		t.Fatalf("%+v", v)
	}
}

// The Elantra was met before its dialect existed: the garage kept it with no dialect. The next start (or Rematch, with no
// connection) reads it as the Elantra, keeps its folder and nickname, and a second pass changes nothing.
func TestRematchUpgradesAKnownVehicle(t *testing.T) {
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "garage.json"), `[{"vin":"5NPDH4AE8EH545238","profile":"","name":"Unknown car (VIN ...545238)","nickname":"my Elantra","year":2014,"folder":"db-545238","check_ok":true,"first_seen":"a","last_seen":"a","matched":false}]`)
	say, err := Rematch(dir)
	if err != nil || !strings.Contains(say, "hyundai-elantra") {
		t.Fatalf("%q %v", say, err)
	}
	vs, _ := loadGarage(dir)
	v := vs[0]
	if v.Dialect != "hyundai-elantra" || !v.Matched || v.Name != "2014 Hyundai Elantra (MD)" || v.Nickname != "my Elantra" || v.Folder != "db-545238" {
		t.Fatalf("%+v", v)
	}
	if again, _ := Rematch(dir); again != "" {
		t.Fatalf("a second pass must change nothing: %q", again)
	}
}

// Meeting a known vehicle again re-matches it too, and a vehicle no dialect fits stays unmatched (generic), never the default.
func TestRegisterRematchesAndUnmatchedStaysUnmatched(t *testing.T) {
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "garage.json"), `[{"vin":"5NPDH4AE8EH545238","dialect":"","name":"x","year":2014,"folder":"db-545238","first_seen":"a","last_seen":"a","matched":false},{"vin":"1HGCM82633A004352","dialect":"","name":"x","year":2003,"folder":"db-004352","first_seen":"a","last_seen":"a","matched":false}]`)
	v, _ := register(dir, "5NPDH4AE8EH545238", true, 2014, time.Now())
	if v.Dialect != "hyundai-elantra" || !v.Matched {
		t.Fatalf("%+v", v)
	}
	u, _ := register(dir, "1HGCM82633A004352", true, 2003, time.Now())
	if u.Dialect != "" || u.Matched {
		t.Fatalf("%+v", u)
	}
}
