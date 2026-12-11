// manual.go: vehicles added by hand. A vehicle whose VIN cannot be read (the 2012 Miata does not give it) is still a vehicle: the
// person adds it with a name and the OBD_dialect that fits it, and it gets a database folder of its own (db-manual-<n>), so its
// data never mixes with another vehicle's. Because nothing can tell the app which vehicle is connected, a manual vehicle NEVER
// starts or stops by itself: the person presses Start with it chosen, and Stop when done. Auto-start and a restarted service
// only ever mean "read the VIN, or record nothing". If a VIN is read later, AttachVIN gives it to the vehicle (folder and data
// stay) and it is matched and identified like any other. Garage entries are never deleted.
package mobile

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"obdx/dialect"
	"obdx/vindecode"
)

// AddManual adds a vehicle by hand: its name (required, so two vehicles of one model can be told apart), the OBD_dialect that fits
// it (an id from Dialects; the generic one when nothing fits) and its model year (0 when not known). It returns the entry as JSON.
func AddManual(dir, dialectID, name string, year int) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 40 {
		return "", errors.New("give the vehicle a name of 1 to 40 characters")
	}
	if dialectID == "" {
		return "", errors.New("choose the OBD_dialect that fits the vehicle")
	}
	d, err := dialect.Get(dialectID)
	if err != nil {
		return "", err
	}
	if year != 0 && (year < 1990 || year > 2100) {
		return "", fmt.Errorf("model year %d is not plausible", year)
	}
	vehicles, err := loadGarage(dir)
	if err != nil {
		return "", err
	}
	next := 1
	for _, v := range vehicles {
		if n, ok := strings.CutPrefix(v.ID, "manual-"); ok {
			if k, err := strconv.Atoi(n); err == nil && k >= next {
				next = k + 1
			}
		}
	}
	stamp := time.Now().UTC().Format(time.RFC3339)
	v := Vehicle{ID: fmt.Sprintf("manual-%d", next), Manual: true, Dialect: d.ID, Matched: true, Name: vehicleName(d, year), Nickname: name,
		Year: year, Folder: fmt.Sprintf("db-manual-%d", next), FirstSeen: stamp, LastSeen: stamp}
	if err := saveGarage(dir, append(vehicles, v)); err != nil {
		return "", err
	}
	b, err := json.Marshal(v)
	return string(b), err
}

// VehicleByID returns one vehicle's entry as JSON (a manual vehicle's "manual-N", or a VIN), so a start for that vehicle can use its
// OBD_dialect and folder.
func VehicleByID(dir, id string) (string, error) {
	vehicles, err := loadGarage(dir)
	if err != nil {
		return "", err
	}
	for _, v := range vehicles {
		if v.ID == id {
			b, err := json.Marshal(v)
			return string(b), err
		}
	}
	return "", fmt.Errorf("no vehicle %q in the garage", id)
}

// AttachVIN gives a manual vehicle the VIN that was read from it. Its folder and data stay; from now on it is a vehicle like any
// other and is matched to an OBD_dialect from the VIN (the person's choice is replaced only if the table says something else).
// It refuses a VIN another vehicle already has.
func AttachVIN(dir, id, vin string) error {
	vin = strings.ToUpper(strings.TrimSpace(vin))
	if _, err := vindecode.Pattern(vin); err != nil {
		return err
	}
	vehicles, err := loadGarage(dir)
	if err != nil {
		return err
	}
	at := -1
	for i, v := range vehicles {
		if v.VIN == vin {
			return fmt.Errorf("%s is already in the garage as %s", vin, vehicleLabel(v))
		}
		if v.ID == id {
			at = i
		}
	}
	if at < 0 || !vehicles[at].Manual {
		return errors.New("only a vehicle added by hand, with no VIN yet, can be given one")
	}
	vehicles[at].VIN, vehicles[at].Manual = vin, false
	rematch(&vehicles[at])
	return saveGarage(dir, vehicles)
}

func vehicleLabel(v Vehicle) string {
	if v.Nickname != "" {
		return v.Nickname
	}
	return v.Name
}
