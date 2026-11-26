// Secrets (API keys): one file per key in the store's .secrets folder, mode 0600 in a 0700 folder,
// with an environment variable that overrides it. The registry below is the one place that names
// them; the costs screen builds a masked field from it for each, and a value is never shown or logged.

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// A Secret is one API key the app can use.
type Secret struct {
	Label string // on the costs screen
	Env   string // the environment variable that overrides the file
	File  string // the file in the .secrets folder
	Used  string // what it is for and where it is sent, shown beside the field
	// Verify makes one real request with the key and says what came back ("gas $4.25/gal, PADD 1B"),
	// plus anything the app should use from it. Saving a key always runs this.
	Verify func(ctx context.Context, key, homeState string) (detail string, result any, err error)
}

var (
	EIAKey = Secret{Label: "EIA key", Env: eiaKeyEnv, File: "eia-api-key", Used: "gas price; sent only to api.eia.gov",
		Verify: func(ctx context.Context, key, state string) (string, any, error) {
			e := NewEIA()
			e.Key = key
			p, err := e.Fetch(ctx, state)
			if err != nil {
				return "", nil, err
			}
			return fmt.Sprintf("gas $%.2f/gal, %s, week of %s", p.Dollars, p.Area, p.Period), p, nil
		}}
	Secrets = []Secret{EIAKey}
)

const secretsDir = ".secrets"

func (s Store) secretPath(sec Secret) string { return filepath.Join(s.Dir, secretsDir, sec.File) }

// SecretValue is the key's value and where it came from ("env", "file" or "" for none). The
// environment wins, so a key set for one run is not shadowed by an old saved one.
func (s Store) SecretValue(sec Secret) (value, from string) {
	if v := strings.TrimSpace(os.Getenv(sec.Env)); v != "" {
		return v, "env"
	}
	if s.Dir == "" {
		return "", ""
	}
	data, err := os.ReadFile(s.secretPath(sec))
	if err != nil {
		return "", ""
	}
	if v := strings.TrimSpace(string(data)); v != "" {
		return v, "file"
	}
	return "", ""
}

// validSecret rejects values that cannot be a key, so a stray paste (a sentence, a second line)
// is caught before it is saved. The message never repeats the value.
func validSecret(v string) error {
	if len(v) < 8 || len(v) > 200 {
		return errors.New("that doesn't look like an API key (wrong length)")
	}
	for _, r := range v {
		if unicode.IsSpace(r) || !unicode.IsPrint(r) {
			return errors.New("an API key has no spaces or line breaks")
		}
	}
	return nil
}

// SaveSecret writes the key, or removes it if value is "". The file is replaced whole, so a
// failed write cannot leave half a key or touch any other secret.
func (s Store) SaveSecret(sec Secret, value string) error {
	if s.Dir == "" {
		return errors.New("saving is unavailable: no config directory (use --dir)")
	}
	path := s.secretPath(sec)
	if value == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := validSecret(value); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // CreateTemp makes it 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(value + "\n"); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
