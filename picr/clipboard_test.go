package main

import (
	"strings"
	"testing"
	"time"
)

func clipModel(t *testing.T) model {
	t.Helper()
	m := newModel(Store{Dir: t.TempDir()})
	m.routes = []Route{
		{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "Walmart", PostedAt: posted},
		{Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "CVS", PostedAt: posted, ClosedAt: posted.Add(time.Hour)},
	}
	m.now = func() time.Time { return posted.Add(2 * time.Hour) }
	m.enterCommandMode()
	return m
}

func TestYCopiesAndPPastesACopyKeepingTheOriginal(t *testing.T) {
	m := clipModel(t)
	m = typeInto(m, "y")
	if len(m.clipboard) != 1 || m.clipboard[0].Vendor != "Walmart" || len(m.routes) != 2 {
		t.Fatalf("clipboard %+v, routes %d", m.clipboard, len(m.routes))
	}
	if !strings.Contains(m.status, "on the clipboard") {
		t.Errorf("status = %q", m.status)
	}
	m = typeInto(m, "P")
	m = typeInto(m, "P")
	if len(m.routes) != 4 || m.routes[2].Vendor != "Walmart" || m.routes[3].Vendor != "Walmart" || len(m.clipboard) != 1 {
		t.Errorf("two pastes make two copies and keep the clipboard: %+v", m.routes)
	}
	if !m.dirty() {
		t.Error("a paste is an unsaved change")
	}
}

func TestXCutsARouteAndItCanBePastedIntoAnotherSet(t *testing.T) {
	m := clipModel(t)
	m.setName = "one"
	m = typeInto(m, "X")
	if len(m.routes) != 1 || len(m.clipboard) != 1 || m.clipboard[0].Vendor != "Walmart" {
		t.Fatalf("after the cut: routes %+v, clipboard %+v", m.routes, m.clipboard)
	}
	m.err = m.store.Save("two", []Route{{Pay: 20, Miles: 5, Duration: time.Hour, Deliveries: 1, PostedAt: posted}})
	if m.err != nil {
		t.Fatal(m.err)
	}
	if err := m.openSet("two"); err != nil {
		t.Fatal(err)
	}
	m.enterCommandMode()
	m = typeInto(m, "P")
	if len(m.routes) != 2 || m.routes[1].Vendor != "Walmart" || !m.routes[1].PostedAt.Equal(posted) {
		t.Errorf("pasted into the other set: %+v", m.routes)
	}
}

func TestPWithNothingCopiedSaysSoAndViewAllIsReadOnlyForCutAndPaste(t *testing.T) {
	m := clipModel(t)
	m = typeInto(m, "P")
	if len(m.routes) != 2 || !strings.Contains(m.status, "Nothing on the clipboard") {
		t.Errorf("status %q, routes %d", m.status, len(m.routes))
	}
	m.clipboard = []Route{m.routes[0]}
	m.viewAll = true
	m = typeInto(m, "X")
	m = typeInto(m, "P")
	if len(m.routes) != 2 || !strings.Contains(m.status, "Read-only") {
		t.Errorf("read-only view changed: %q, %d routes", m.status, len(m.routes))
	}
	m.routes[0].Set = "somefile"
	m = typeInto(m, "y") // copying is fine while looking at every set
	if len(m.clipboard) != 1 || m.clipboard[0].Set != "" {
		t.Errorf("copied from the all-sets view: %+v", m.clipboard)
	}
}
