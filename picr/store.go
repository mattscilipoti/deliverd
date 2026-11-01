// Store: named sets of routes saved as one JSON file each; validates names and lists, loads and
// saves sets.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Store keeps named sets of routes as one JSON file each in Dir.
type Store struct{ Dir string }

const storeExt = ".json"

// DefaultStoreDir is <user config dir>/deliverd/picr. It sits under deliverd's
// config directory so the dev container's saved-loads volume covers it.
func DefaultStoreDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "deliverd", "picr"), nil
}

type savedSet struct {
	Name   string  `json:"name"`
	Routes []Route `json:"routes"`
}

// ValidateName returns the trimmed name, or an error if it can't be a file name.
func ValidateName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", errors.New("name can't be empty")
	case len(name) > 60:
		return "", errors.New("name must be 60 characters or fewer")
	case strings.HasPrefix(name, "."):
		return "", errors.New("name can't start with a dot")
	case strings.ContainsAny(name, `/\:*?"<>|`) || strings.ContainsFunc(name, func(r rune) bool { return r < 32 }):
		return "", errors.New(`name can't contain / \ : * ? " < > |`)
	}
	return name, nil
}

func (s Store) path(name string) string { return filepath.Join(s.Dir, name+storeExt) }

// Exists reports whether a set with this name is saved.
func (s Store) Exists(name string) bool {
	_, err := os.Stat(s.path(name))
	return err == nil
}

// Save writes routes under name, replacing any existing set of that name. The
// write goes to a temp file first so a failure can't corrupt an existing save.
func (s Store) Save(name string, routes []Route) error {
	name, err := ValidateName(name)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(savedSet{Name: name, Routes: routes}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".tmp-*")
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
	return os.Rename(tmp.Name(), s.path(name))
}

func (s Store) Load(name string) ([]Route, error) {
	name, err := ValidateName(name)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(s.path(name))
	if err != nil {
		return nil, err
	}
	var ss savedSet
	if err := json.Unmarshal(data, &ss); err != nil {
		return nil, fmt.Errorf("%s is not a valid saved set: %w", name, err)
	}
	for i, r := range ss.Routes {
		bad := math.IsNaN(r.Pay) || math.IsNaN(r.Miles) || math.IsNaN(r.HeaviestLb) ||
			r.Pay < 0 || r.Miles <= 0 || r.Duration <= 0 || r.Deliveries < 1 || r.HeaviestLb < 0
		for _, f := range []float64{r.TotalLb, r.MaxDimIn, r.TravelMiles} {
			bad = bad || math.IsNaN(f) || math.IsInf(f, 0) || f < 0
		}
		bad = bad || r.Items < 0 || r.TravelTime < 0
		if bad {
			return nil, fmt.Errorf("%s: route #%d has an invalid pay, miles, time, deliveries, weight, size or travel", name, i+1)
		}
	}
	return ss.Routes, nil
}

// List returns saved set names, sorted. A missing directory means none saved.
func (s Store) List() ([]string, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || strings.HasPrefix(n, ".") || !strings.HasSuffix(n, storeExt) {
			continue
		}
		names = append(names, strings.TrimSuffix(n, storeExt))
	}
	sort.Strings(names)
	return names, nil
}
