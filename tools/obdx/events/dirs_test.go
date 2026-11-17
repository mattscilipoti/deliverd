package events

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDevAndRealDataFolders(t *testing.T) {
	t.Setenv("OBDX_DIR", "")
	defer func(d bool) { dev = d }(dev)

	SetMode(false, false)
	if Release() {
		t.Fatal("a test binary is not a release build")
	}
	if !DevMode() || !strings.HasSuffix(DefaultDir(), filepath.Join("tools", "obdx", "devdata")) {
		t.Errorf("go run / go test must use development data: dev=%v dir=%s", DevMode(), DefaultDir())
	}
	if Banner() == "" || !strings.Contains(Banner(), "DEV data") || !strings.Contains(Banner(), "-prod") {
		t.Errorf("banner %q", Banner())
	}

	SetMode(false, true) // -prod
	home, _ := os.UserHomeDir()
	if DevMode() || DefaultDir() != filepath.Join(home, ".local", "share", "obdx") || Banner() != "" {
		t.Errorf("-prod must use the real folder with no banner: %s %q", DefaultDir(), Banner())
	}
	SetMode(true, true) // -dev wins when both are given
	if !DevMode() {
		t.Error("-dev must win")
	}
}

func TestOBDXDirOverridesBothModes(t *testing.T) {
	defer func(d bool) { dev = d }(dev)
	t.Setenv("OBDX_DIR", "somewhere/else")
	abs, _ := filepath.Abs("somewhere/else")
	for _, prod := range []bool{false, true} {
		SetMode(false, prod)
		if DefaultDir() != abs {
			t.Errorf("prod=%v: %s, want %s", prod, DefaultDir(), abs)
		}
	}
	if DefaultPath() != filepath.Join(abs, "events.jsonl") {
		t.Errorf("events path %s", DefaultPath())
	}
}
