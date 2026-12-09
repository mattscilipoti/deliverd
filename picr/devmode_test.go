package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestADevelopmentBuildUsesDevelopmentDataUnlessToldOtherwise(t *testing.T) {
	if Release() {
		t.Fatal("tests are never a release build")
	}
	for _, c := range []struct{ dev, prod, want bool }{{false, false, true}, {true, false, true}, {false, true, false}} {
		if got := DevMode(c.dev, c.prod); got != c.want {
			t.Errorf("DevMode(--dev=%v, --prod=%v) = %v, want %v", c.dev, c.prod, got, c.want)
		}
	}
	release = "true"
	defer func() { release = "" }()
	if DevMode(false, false) || !DevMode(true, false) {
		t.Error("a release build uses real data unless --dev")
	}
}

func TestDevelopmentDataLivesInTheSourceTreeAndItsGigsStayInIt(t *testing.T) {
	dir, err := DevStoreDir()
	if err != nil || filepath.Base(dir) != "devdata" || filepath.Base(filepath.Dir(dir)) != "picr" {
		t.Errorf("picr/devdata expected, got %q, %v", dir, err)
	}
	real, _ := DefaultStoreDir()
	if dir == real || strings.HasPrefix(DevGigsPath(dir), filepath.Dir(real)) {
		t.Errorf("development data must not be the real data: %q", dir)
	}
}

func TestTheHeaderSaysDevelopmentDataInRed(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	if strings.Contains(plainText(m.View()), "DEV DATA") {
		t.Error("no bar on real data")
	}
	m.dev = true
	if !strings.Contains(plainText(m.View()), "DEV DATA") {
		t.Error("the bar says so")
	}
}
