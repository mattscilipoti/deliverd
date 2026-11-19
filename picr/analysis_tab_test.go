package main

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestTheAnalysisTabIsFirstAndShownAtStartAndItsKeyIsTheWayBack(t *testing.T) {
	if ProductionTab != tabAnalysis || panelTabs[0].tab != tabAnalysis || panelTabs[0].name != "Analysis" || panelTabs[0].key != "1" {
		t.Fatalf("production tab %v, first tab %+v", ProductionTab, panelTabs[0])
	}
	was := DefaultTab
	DefaultTab = ProductionTab // the other tests pin Alerts; this one starts as the program does
	defer func() { DefaultTab = was }()
	m := press(newModel(Store{}), tea.KeyEsc)
	if m.panelTab != tabAnalysis {
		t.Fatalf("starts on %v", m.panelTab)
	}
	m = typeInto(m, "2") // Alerts
	if m.panelTab != tabAlerts {
		t.Fatalf("2 shows %v", m.panelTab)
	}
	m = typeInto(m, "2") // the key of the tab shown goes back to the one shown at start
	if m.panelTab != tabAnalysis {
		t.Errorf("the key of the tab shown went to %v, not back to Analysis", m.panelTab)
	}
	m = typeInto(m, "1") // already on it: it stays
	if m.panelTab != tabAnalysis {
		t.Errorf("1 on Analysis left it: %v", m.panelTab)
	}
}
