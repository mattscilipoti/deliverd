// Helpers for the scanin tests.

package main

import (
	"encoding/json"

	"triplog/core"
)

func jsonUnmarshal(raw []byte, v any) error { return json.Unmarshal(raw, v) }

func openForTest(path string) (*core.SQLiteStore, error) { return core.OpenSQLiteAs(path, "scanin") }
