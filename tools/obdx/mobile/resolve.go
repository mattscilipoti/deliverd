// resolve.go: Resolve, the one call that says which vehicle a recording is for and where it goes. Either the VIN is read from the
// car (key "auto") and found or added in the garage, or the vehicle is one the person chose from the garage (its id). Either way the
// answer carries everything the recorder needs to start: the vehicle, its OBD_dialect, its database folder, and how it was found.
// The phone's start code used to do this in pieces (identify, vehicleByID, the name, the dialect fallback); it now calls this once.
package mobile

import (
	"encoding/json"
	"errors"

	"obdx/dialect"
)

// AutoKey asks Resolve to read the VIN from the car.
const AutoKey = "auto"

// Resolved is Resolve's answer: the vehicle's garage entry plus how it was found.
type Resolved struct {
	Vehicle
	// Display is what the screen calls the vehicle: its nickname, else its name.
	Display string `json:"display"`
	// ByHand is true when the person chose the vehicle from the garage (nothing was read from the car, so nothing starts or stops
	// it by itself); false when the VIN was read from the car.
	ByHand bool `json:"by_hand"`
}

// Resolve finds the vehicle for key: "auto" (or empty) reads the VIN through t and finds or adds the vehicle; any other key is a
// vehicle id in the garage (t is not used). The result is Resolved as JSON. A vehicle with no matching OBD_dialect gets the generic
// dialect for this run, never another vehicle's (the garage file keeps "" so a dialect added later takes over). An error means no
// vehicle: the VIN was not read, or the id is not in the garage; the caller records nothing.
func Resolve(dir, key string, t Transport) (string, error) {
	r, err := resolve(dir, key, t)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(r)
	return string(b), err
}

func resolve(dir, key string, t Transport) (Resolved, error) {
	var r Resolved
	if key == "" || key == AutoKey {
		v, err := identify(dir, t)
		if err != nil {
			return r, err
		}
		r.Vehicle = v
	} else {
		vehicles, err := loadGarage(dir)
		if err != nil {
			return r, err
		}
		found := false
		for _, v := range vehicles {
			if v.ID == key {
				r.Vehicle, found = v, true
				break
			}
		}
		if !found {
			return r, errors.New("no vehicle \"" + key + "\" in the garage")
		}
		r.ByHand = true
	}
	if r.Dialect == "" {
		r.Dialect = dialect.Generic
	}
	r.Display = r.Nickname
	if r.Display == "" {
		r.Display = r.Name
	}
	return r, nil
}
