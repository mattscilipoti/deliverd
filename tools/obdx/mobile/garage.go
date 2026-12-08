// garage.go: the cars this phone has met, by VIN. The recorder reads the VIN from the car, finds (or adds) the
// car here, and records into that car's own database folder, so two cars of one model (or a car being looked at
// before buying) never share data, and nobody has to choose the vehicle by hand. A VIN's first digits say which
// profile (the adapter start-up, the channels, the thresholds) fits; a VIN that matches none is still kept, with
// its own folder, and records on the generic profile (standard channels only) until a profile is added. It is never
// recorded as the default car: a Prius profile on another make reads the wrong channels under the wrong name.
// The file is garage.json in the app's files folder. Nothing is ever deleted from it.
package mobile

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"obdx/carcheck"
	"obdx/profile"
	"obdx/vindecode"
)

// Car is one VIN's entry.
type Car struct {
	VIN       string          `json:"vin"`
	Profile   string          `json:"profile"`  // the profile id that fits it; "" when no profile matched
	Name      string          `json:"name"`     // the profile's name, or "Unknown car (VIN ...)"
	Nickname  string          `json:"nickname"` // the person's own name for it (optional)
	Year      int             `json:"year"`     // model year from the VIN
	Folder    string          `json:"folder"`   // this car's database folder inside the app's files
	CheckOK   bool            `json:"check_ok"` // the VIN's check digit matched
	FirstSeen string          `json:"first_seen"`
	LastSeen  string          `json:"last_seen"`
	Decoded   *vindecode.Info `json:"decoded,omitempty"` // make, model, year, engine from NHTSA's decoder (see LookupURL); nil until looked up
	Matched   bool            `json:"matched"`           // true when the VIN's first digits matched a known model
}

// vinModels maps the start of a VIN to a profile id. Verified: the Miata's (JM1NC..., read on the car
// 2026-12-02) and the Elantra's (5NPDH4AE..., 2026-12-06). The Prius v prefix is from the 2013 car's VIN family; the 2012 car has not been read yet. The
// Buick prefix is a guess from the make's code. A year-specific profile wins when the model year matches.
var vinModels = []struct {
	Prefix  string
	Profile string
	ByYear  map[int]string
}{
	{"JTDZN3EU", "prius-v", map[int]string{2012: "prius-v-2012"}},
	{"JM1NC", "mazda-nc", nil},
	{"5NPDH4AE", "hyundai-elantra", nil}, // read on the car 2026-12-06: a 2014 Elantra sedan (VIN 5NPDH4AE8EH...)
	{"KL4", "buick-encore", nil},
	{"5NPDH", "hyundai-elantra", nil}, // Elantra sedan built in Alabama; a guess, not read from the car
	{"KMHDH", "hyundai-elantra", nil}, // built in Korea
}

func matchProfile(vin string, year int) string {
	for _, m := range vinModels {
		if strings.HasPrefix(vin, m.Prefix) {
			if p, ok := m.ByYear[year]; ok {
				return p
			}
			return m.Profile
		}
	}
	return ""
}

func garagePath(dir string) string { return filepath.Join(dir, "garage.json") }

func loadGarage(dir string) ([]Car, error) {
	b, err := os.ReadFile(garagePath(dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cars []Car
	return cars, json.Unmarshal(b, &cars)
}

func saveGarage(dir string, cars []Car) error {
	b, err := json.MarshalIndent(cars, "", "  ")
	if err != nil {
		return err
	}
	tmp := garagePath(dir) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, garagePath(dir))
}

// register finds the VIN in the garage or adds it, and returns its entry. A new car whose profile's old
// folder (db, db-prius-v-2012...: made before cars were told apart by VIN) holds data nobody else claimed
// adopts that folder, so the existing recordings stay with the car they came from; any other new car gets a
// folder of its own.
func register(dir, vin string, checkOK bool, year int, now time.Time) (Car, error) {
	cars, err := loadGarage(dir)
	if err != nil {
		return Car{}, err
	}
	stamp := now.UTC().Format(time.RFC3339)
	for i := range cars {
		if cars[i].VIN == vin {
			cars[i].LastSeen = stamp
			return cars[i], saveGarage(dir, cars)
		}
	}
	c := Car{VIN: vin, Year: year, CheckOK: checkOK, FirstSeen: stamp, LastSeen: stamp}
	c.Profile = matchProfile(vin, year)
	c.Matched = c.Profile != ""
	tail := vin[len(vin)-6:]
	if p, err := profile.Get(c.Profile); c.Matched && err == nil {
		c.Name = p.Name
	} else {
		c.Name = "Unknown car (VIN ..." + tail + ")"
	}
	c.Folder = "db-" + strings.ToLower(tail)
	if c.Matched {
		old := DBFolder(c.Profile)
		claimed := false
		for _, o := range cars {
			claimed = claimed || o.Folder == old
		}
		if _, err := os.Stat(filepath.Join(dir, old)); err == nil && !claimed {
			c.Folder = old
		}
	}
	cars = append(cars, c)
	return c, saveGarage(dir, cars)
}

// Identify connects through t, reads the VIN and returns the car's entry as JSON (see Car), adding it to the
// garage in dir (the app's files folder) the first time. An error means the VIN could not be read (car asleep,
// no adapter): the caller falls back to the vehicle chosen by hand. Do not call it while the recorder runs: the
// adapter takes one connection. Connect again afterwards (Start does) and the previous link is dropped.
func Identify(dir string, t Transport) (string, error) {
	if t == nil {
		return "", errors.New("mobile: no transport")
	}
	l, err := t.Connect()
	if err != nil {
		return "", err
	}
	a := adapter{l}
	send := func(cmd string, timeout time.Duration) string {
		s, err := a.Send(cmd, timeout)
		if err != nil {
			return ""
		}
		return s
	}
	init := []string{}
	if p, err := profile.Get(""); err == nil {
		init = p.Init
	}
	vin, ok, year := carcheck.ReadVIN(send, init)
	if vin == "" {
		return "", errors.New("the car did not give its VIN (ignition on? some cars do not answer)")
	}
	c, err := register(dir, vin, ok, year, time.Now())
	if err != nil {
		return "", err
	}
	if c.Profile == "" {
		c.Profile = profile.Generic // for this run; the file keeps "" (no profile matched) so a profile added later takes over
	}
	b, err := json.Marshal(c)
	return string(b), err
}

// Garage lists the cars as a JSON array (most recently seen first is the caller's job; the file keeps first-seen order).
func Garage(dir string) (string, error) {
	cars, err := loadGarage(dir)
	if err != nil {
		return "", err
	}
	if cars == nil {
		cars = []Car{}
	}
	b, err := json.Marshal(cars)
	return string(b), err
}

// SetNickname gives a car (by VIN) the person's own name for it.
func SetNickname(dir, vin, nick string) error {
	cars, err := loadGarage(dir)
	if err != nil {
		return err
	}
	for i := range cars {
		if cars[i].VIN == vin {
			cars[i].Nickname = strings.TrimSpace(nick)
			return saveGarage(dir, cars)
		}
	}
	return errors.New("no car with that VIN")
}

// LookupURL is the request that names the car's model: the VIN with its individual part (check digit, plant, serial) replaced by
// "*" (package vindecode). The app makes the request with Android's own networking and gives the reply to SaveDecoded.
func LookupURL(vin string) (string, error) { return vindecode.URL(vin) }

// SaveDecoded reads the decoder's reply body for the car with this VIN and keeps what it says in the garage. A car no profile
// matched (so it was called "Unknown car (VIN ...)") is now called by its model, for example "2014 Hyundai Elantra"; a car that
// has a profile keeps the profile's name. It never changes the profile: naming a car is not choosing how to record it.
// It returns the car's entry as JSON.
func SaveDecoded(dir, vin, body string) (string, error) {
	info, err := vindecode.Parse([]byte(body))
	if err != nil {
		return "", err
	}
	cars, err := loadGarage(dir)
	if err != nil {
		return "", err
	}
	for i := range cars {
		if cars[i].VIN != vin {
			continue
		}
		cars[i].Decoded = &info
		if !cars[i].Matched {
			cars[i].Name = info.Name()
		}
		if err := saveGarage(dir, cars); err != nil {
			return "", err
		}
		b, err := json.Marshal(cars[i])
		return string(b), err
	}
	return "", errors.New("no car with that VIN")
}
