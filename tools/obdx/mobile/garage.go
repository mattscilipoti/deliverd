// garage.go: the vehicles this phone has met, by VIN. The recorder reads the VIN from the vehicle, finds (or adds) it here, and
// records into that vehicle's own database folder (db-<last 6 of the VIN>), so two vehicles of one model (or one being looked at
// before buying) never share data, and nobody has to choose by hand. The VIN's first characters and model year say which
// OBD_dialect fits (package dialect: dialect.ForVIN); a VIN that matches none is still kept, with its own folder, and records on the
// generic dialect (standard channels only) until a dialect is added. It is never recorded on the default dialect: a Prius
// dialect on another make reads the wrong channels under the wrong name. Folders made before vehicles were told apart by VIN
// (db, db-<dialect>) are copied onto their vehicle by migrate.go. The file is garage.json in the app's files folder; nothing is
// ever deleted from it, and files written when this was "cars" with a "profile" key are still read.
package mobile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"obdx/carcheck"
	"obdx/dialect"
	"obdx/vindecode"
)

// Vehicle is one vehicle's entry: one VIN, or a vehicle added by hand.
type Vehicle struct {
	// ID names the vehicle inside the app: its VIN, or "manual-N" for a vehicle added by hand that has no VIN yet (see manual.go).
	ID string `json:"id"`
	// Manual is true while the vehicle has no VIN: nothing can identify it, so nothing starts or stops its recording by itself.
	Manual   bool   `json:"manual"`
	VIN      string `json:"vin"`
	Dialect  string `json:"dialect"`  // the OBD_dialect id that fits it; "" when none matched
	Name     string `json:"name"`     // the dialect's name, or "Unknown vehicle (VIN ...)"
	Nickname string `json:"nickname"` // the person's own name for it (optional)
	Year     int    `json:"year"`     // model year from the VIN
	Folder   string `json:"folder"`   // this vehicle's database folder inside the app's files
	// LegacyFolder is the folder this vehicle's data had before it was copied to Folder (see migrate.go). It is kept until the person
	// confirms the copy by deleting it; "" when there is none.
	LegacyFolder string `json:"legacy_folder,omitempty"`
	// OldProfile reads the key this field had when the file said "profile" (before the OBD_dialect rename). It is moved into Dialect
	// on load and never written back.
	OldProfile string          `json:"profile,omitempty"`
	CheckOK    bool            `json:"check_ok"` // the VIN's check digit matched
	FirstSeen  string          `json:"first_seen"`
	LastSeen   string          `json:"last_seen"`
	Decoded    *vindecode.Info `json:"decoded,omitempty"` // make, model, year, engine from NHTSA's decoder (see LookupURL); nil until looked up
	Matched    bool            `json:"matched"`           // true when the VIN matched a known OBD_dialect
}

func garagePath(dir string) string { return filepath.Join(dir, "garage.json") }

func loadGarage(dir string) ([]Vehicle, error) {
	b, err := os.ReadFile(garagePath(dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var vehicles []Vehicle
	if err := json.Unmarshal(b, &vehicles); err != nil {
		return nil, err
	}
	for i := range vehicles {
		if vehicles[i].Dialect == "" && vehicles[i].OldProfile != "" {
			vehicles[i].Dialect = vehicles[i].OldProfile
		}
		vehicles[i].OldProfile = ""
		if vehicles[i].ID == "" {
			vehicles[i].ID = vehicles[i].VIN
		}
		vehicles[i].Manual = vehicles[i].VIN == ""
		// A legacy copy the person deleted (in Databases) is no longer there to confirm.
		if lf := vehicles[i].LegacyFolder; lf != "" {
			if st, err := os.Stat(filepath.Join(dir, lf)); err != nil || !st.IsDir() {
				vehicles[i].LegacyFolder = ""
			}
		}
	}
	return vehicles, nil
}

func saveGarage(dir string, vehicles []Vehicle) error {
	b, err := json.MarshalIndent(vehicles, "", "  ")
	if err != nil {
		return err
	}
	tmp := garagePath(dir) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, garagePath(dir))
}

// vehicleName is what a vehicle is called when the person has not named it: its model year (from its VIN) and its dialect's name, "2013 Toyota
// Prius v". The year is the vehicle's, the name the dialect's; neither is stored in the other.
func vehicleName(d dialect.Dialect, year int) string {
	if year > 0 {
		return fmt.Sprintf("%d %s", year, d.Name)
	}
	return d.Name
}

// register finds the VIN in the garage or adds it, and returns its entry. A new vehicle gets a folder of its own, db-<last 6 of the
// VIN>; data in an older folder is copied onto it by claimLegacy, never adopted in place.
func register(dir, vin string, checkOK bool, year int, now time.Time) (Vehicle, error) {
	vehicles, err := loadGarage(dir)
	if err != nil {
		return Vehicle{}, err
	}
	stamp := now.UTC().Format(time.RFC3339)
	for i := range vehicles {
		if vin != "" && vehicles[i].VIN == vin {
			vehicles[i].LastSeen = stamp
			rematch(&vehicles[i])
			return vehicles[i], saveGarage(dir, vehicles)
		}
	}
	c := Vehicle{ID: vin, VIN: vin, Year: year, CheckOK: checkOK, FirstSeen: stamp, LastSeen: stamp}
	c.Dialect = dialect.ForVIN(vin, year)
	c.Matched = c.Dialect != ""
	tail := vin[len(vin)-6:]
	if p, err := dialect.Get(c.Dialect); c.Matched && err == nil {
		c.Name = vehicleName(p, year)
	} else {
		c.Name = "Unknown vehicle (VIN ..." + tail + ")"
	}
	c.Folder = vinFolder(vin)
	vehicles = append(vehicles, c)
	claimLegacy(dir, vehicles, len(vehicles)-1)
	if err := saveGarage(dir, vehicles); err != nil {
		return Vehicle{}, err
	}
	return vehicles[len(vehicles)-1], nil
}

// rematch asks the OBD_dialect table again which dialect fits a vehicle already in the garage, because the table improves (the
// Elantra was met before its dialect existed and stayed "unknown"). It returns a line saying what changed, or "". A vehicle
// moves to the dialect that now fits; it is never moved to none (a dialect that was removed from the table keeps the vehicle on
// the id it had, which Get then refuses, so the app stops and says so rather than guessing). The folder and the data do not
// change: only how the vehicle is read from now on. A vehicle that is still unmatched stays so, and records on the generic dialect.
func rematch(v *Vehicle) string {
	now := dialect.ForVIN(v.VIN, v.Year)
	if now == "" || now == v.Dialect {
		return ""
	}
	d, err := dialect.Get(now)
	if err != nil {
		return ""
	}
	was := v.Dialect
	if was == "" {
		was = "no dialect (generic)"
	}
	v.Dialect, v.Matched, v.Name = now, true, vehicleName(d, v.Year)
	return fmt.Sprintf("%s: now read as %s (was %s)", v.VIN, now, was)
}

// Rematch applies rematch to every vehicle in the garage and returns one line per change (for the app's log). It needs no
// connection to the vehicle: the stored VIN and model year are enough, so the garage is right before the next Start.
func Rematch(dir string) (string, error) {
	vehicles, err := loadGarage(dir)
	if err != nil {
		return "", err
	}
	var say strings.Builder
	for i := range vehicles {
		if l := rematch(&vehicles[i]); l != "" {
			say.WriteString(l + "\n")
		}
	}
	if say.Len() == 0 {
		return "", nil
	}
	return say.String(), saveGarage(dir, vehicles)
}

// vinFolder is a vehicle's own database folder: db-<last 6 of its VIN, lower case>.
func vinFolder(vin string) string { return "db-" + strings.ToLower(vin[len(vin)-6:]) }

// identify connects through t, reads the VIN and returns the vehicle's entry, adding it to the garage in dir (the app's files
// folder) the first time. An error means the VIN could not be read (vehicle asleep, no adapter). Do not call it while the recorder
// runs: the adapter takes one connection. Connect again afterwards (Start does) and the previous link is dropped.
func identify(dir string, t Transport) (Vehicle, error) {
	if t == nil {
		return Vehicle{}, errors.New("mobile: no transport")
	}
	l, err := t.Connect()
	if err != nil {
		return Vehicle{}, err
	}
	a := adapter{l}
	send := func(cmd string, timeout time.Duration) string {
		s, err := a.Send(cmd, timeout)
		if err != nil {
			return ""
		}
		return s
	}
	init := dialect.InitCAN11()
	vin, ok, year := carcheck.ReadVIN(send, init)
	if vin == "" {
		return Vehicle{}, errors.New("the vehicle did not give its VIN (ignition on? some vehicles do not answer)")
	}
	return register(dir, vin, ok, year, time.Now())
}

// Garage lists the vehicles as a JSON array (most recently seen first is the caller's job; the file keeps first-seen order).
func Garage(dir string) (string, error) {
	vehicles, err := loadGarage(dir)
	if err != nil {
		return "", err
	}
	if vehicles == nil {
		vehicles = []Vehicle{}
	}
	b, err := json.Marshal(vehicles)
	return string(b), err
}

// SetNickname gives a vehicle (by id: its VIN, or manual-N) the person's own name for it.
func SetNickname(dir, id, nick string) error {
	vehicles, err := loadGarage(dir)
	if err != nil {
		return err
	}
	for i := range vehicles {
		if id != "" && vehicles[i].ID == id {
			vehicles[i].Nickname = strings.TrimSpace(nick)
			return saveGarage(dir, vehicles)
		}
	}
	return errors.New("no vehicle with that VIN")
}

// LookupURL is the request that names the vehicle's model: the VIN with its individual part (check digit, plant, serial) replaced by
// "*" (package vindecode). The app makes the request with Android's own networking and gives the reply to SaveDecoded.
func LookupURL(vin string) (string, error) { return vindecode.URL(vin) }

// SaveDecoded reads the decoder's reply body for the vehicle with this VIN and keeps what it says in the garage. A vehicle no dialect
// matched (so it was called "Unknown vehicle (VIN ...)") is now called by its model, for example "2014 Hyundai Elantra"; a vehicle that
// has a dialect keeps the dialect's name. It never changes the dialect: naming a vehicle is not choosing how to read it.
// It returns the vehicle's entry as JSON.
func SaveDecoded(dir, vin, body string) (string, error) {
	info, err := vindecode.Parse([]byte(body))
	if err != nil {
		return "", err
	}
	vehicles, err := loadGarage(dir)
	if err != nil {
		return "", err
	}
	for i := range vehicles {
		if vin == "" || vehicles[i].VIN != vin {
			continue
		}
		vehicles[i].Decoded = &info
		if !vehicles[i].Matched {
			vehicles[i].Name = info.Name()
		}
		if err := saveGarage(dir, vehicles); err != nil {
			return "", err
		}
		b, err := json.Marshal(vehicles[i])
		return string(b), err
	}
	return "", errors.New("no vehicle with that VIN")
}
