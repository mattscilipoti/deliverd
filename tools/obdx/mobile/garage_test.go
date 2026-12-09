package mobile

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"obdx/profile"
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

// A car with no profile is recorded on the generic profile, never on the default (the Prius).
func TestIdentifyUnknownCarIsGenericNotPrius(t *testing.T) {
	dir := t.TempDir()
	out, err := Identify(dir, vinTransport{"1HGCR2F3XEA123456"}) // a 2014 Honda: no profile for it
	if err != nil {
		t.Fatal(err)
	}
	var c Car
	if err := json.Unmarshal([]byte(out), &c); err != nil {
		t.Fatal(err)
	}
	if c.Profile != profile.Generic || c.Matched || c.Year != 2014 || c.Folder != "db-123456" || !strings.Contains(c.Name, "Unknown") {
		t.Fatalf("unknown car: %+v", c)
	}
	cars, _ := loadGarage(dir)
	if cars[0].Profile != "" {
		t.Fatalf("the garage file must keep no profile, so a later profile takes over: %+v", cars[0])
	}
	p, _ := profile.Get(c.Profile)
	if p.Plan().Has("odometer") || p.Plan().Has("hv_soc") {
		t.Fatalf("the generic plan must not read hybrid or odometer channels")
	}
}

// The Elantra's VIN (the serial digits here are made up) finds its profile and its year.
func TestIdentifyElantra(t *testing.T) {
	out, err := Identify(t.TempDir(), vinTransport{"5NPDH4AE8EH000000"})
	if err != nil {
		t.Fatal(err)
	}
	var c Car
	if err := json.Unmarshal([]byte(out), &c); err != nil {
		t.Fatal(err)
	}
	if c.Profile != "hyundai-elantra" || !c.Matched || c.Year != 2014 {
		t.Fatalf("elantra: %+v", c)
	}
}

func TestSaveDecodedNamesAnUnknownCarButNotAProfileCar(t *testing.T) {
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
	var c Car
	json.Unmarshal([]byte(out), &c)
	if c.Name != "2003 Honda Accord" || c.Decoded == nil || c.Decoded.Engine != "2.4 L gasoline" || c.Profile != "" {
		t.Fatalf("%+v", c)
	}
	// a car with a profile keeps the profile's name and profile
	p, _ := register(dir, "JTDZN3EU0D3123456", true, 2013, now)
	out, _ = SaveDecoded(dir, p.VIN, `{"Results":[{"Make":"TOYOTA","Model":"Prius v","ModelYear":"2013"}]}`)
	json.Unmarshal([]byte(out), &c)
	if c.Name != p.Name || c.Profile != "prius-v" || c.Decoded == nil {
		t.Fatalf("%+v", c)
	}
	if _, err := SaveDecoded(dir, "NOPE", body); err == nil {
		t.Fatal("unknown VIN must fail")
	}
	if u, err := LookupURL("1HGCM82633A004352"); err != nil || strings.Contains(u, "123456") {
		t.Fatalf("the URL must not carry the individual part: %q %v", u, err)
	}
}
