// The vehicles file: every vehicle, one active; where it lives, and reading and writing it.

package vehicle

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// FileName is the vehicles file's name.
const FileName = "vehicles.json"

// Dir is the folder the vehicles file is in. Real data is <user config dir>/deliverd; development data (dev true) is
// common/devdata in the source tree this was built from (found from the source path, so it works from any directory), else
// <user config dir>/deliverd/common-dev. Each app's own -dev, -prod and release build decide dev, as for its other data.
func Dir(dev bool) (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	if !dev {
		return filepath.Join(base, "deliverd"), nil
	}
	if _, file, _, ok := runtime.Caller(0); ok {
		root := filepath.Dir(filepath.Dir(file)) // .../common (this file is common/vehicle/file.go)
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			return filepath.Join(root, "devdata"), nil
		}
	}
	return filepath.Join(base, "deliverd", "common-dev"), nil
}

type saved struct {
	Vehicles []Vehicle `json:"vehicles"`
}

// Normalise gives every vehicle an ID and leaves exactly one active: the first that was, else the first. An empty list is the
// default vehicle.
func Normalise(list []Vehicle) []Vehicle {
	if len(list) == 0 {
		return []Vehicle{Default()}
	}
	active := -1
	for i := range list {
		if list[i].ID == "" {
			list[i].ID = NewID()
		}
		if list[i].Active && active < 0 {
			active = i
		}
		list[i].Active = false
	}
	list[max(active, 0)].Active = true
	return list
}

// Current is the active vehicle of a normalised list.
func Current(list []Vehicle) Vehicle {
	for _, v := range list {
		if v.Active {
			return v
		}
	}
	if len(list) > 0 {
		return list[0]
	}
	return Default()
}

// Load reads the vehicles file; with none saved, the list is the default vehicle alone. A file in picr's old form (one cargo box
// as cargoH, cargoW and cargoD) reads as the seats-down box.
func Load(path string) ([]Vehicle, error) {
	if path == "" {
		return Normalise(nil), nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Normalise(nil), nil
	}
	if err != nil {
		return Normalise(nil), err
	}
	var f saved
	if err := json.Unmarshal(data, &f); err != nil {
		return Normalise(nil), fmt.Errorf("%s is not valid: %w", filepath.Base(path), err)
	}
	for _, v := range f.Vehicles {
		if err := v.Validate(); err != nil {
			return Normalise(nil), fmt.Errorf("%s: %s: %w", filepath.Base(path), v.DisplayName(), err)
		}
	}
	return Normalise(f.Vehicles), nil
}

// Save writes the list whole, through a temporary file, so a crash never leaves half a file.
func Save(path string, list []Vehicle) error {
	if path == "" {
		return errors.New("saving is unavailable: no config directory (use -dir)")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(saved{Vehicles: Normalise(list)}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
