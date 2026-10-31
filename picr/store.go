package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Store keeps the route list as one JSON file.
type Store struct{ Path string }

// DefaultStorePath is <user config dir>/picr/routes.json.
func DefaultStorePath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "picr", "routes.json"), nil
}

// Load returns the saved routes; a missing file is an empty list.
func (s Store) Load() ([]Route, error) {
	if s.Path == "" {
		return nil, nil
	}
	b, err := os.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var routes []Route
	if err := json.Unmarshal(b, &routes); err != nil {
		return nil, err
	}
	return routes, nil
}

// Save writes routes via a temp file so a failure can't corrupt the old list.
func (s Store) Save(routes []Route) error {
	if s.Path == "" {
		return errors.New("saving is off: no config directory")
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(routes, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.Path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.Path)
}
