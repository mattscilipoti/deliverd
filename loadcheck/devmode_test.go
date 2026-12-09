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
			t.Errorf("DevMode(-dev=%v, -prod=%v) = %v, want %v", c.dev, c.prod, got, c.want)
		}
	}
	release = "true"
	defer func() { release = "" }()
	if DevMode(false, false) || !DevMode(true, false) {
		t.Error("a release build uses real data unless -dev")
	}
}

func TestDevelopmentDataLivesInTheSourceTree(t *testing.T) {
	dir, err := DevStoreDir()
	if err != nil || filepath.Base(dir) != "devdata" || filepath.Base(filepath.Dir(dir)) != "loadcheck" {
		t.Errorf("loadcheck/devdata expected, got %q, %v", dir, err)
	}
	if real, _ := DefaultStoreDir(); dir == real {
		t.Errorf("development data must not be the real data: %q", dir)
	}
}

func TestTheMainScreenSaysDevelopmentDataInRed(t *testing.T) {
	m := newModel(options{})
	if strings.Contains(m.View(), "DEV DATA") {
		t.Error("no bar on real data")
	}
	m.dev = true
	if !strings.Contains(m.View(), "DEV DATA") {
		t.Error("the bar says so")
	}
}
