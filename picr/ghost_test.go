package main

import (
	"testing"
)

func TestTheGhostTableSuggestsFitPickupsAndOriginOnlyWhileTheEmptyFieldHasTheCursor(t *testing.T) {
	m := newModel(Store{})
	for field, want := range map[int]string{fFit: "easy", fPickups: "n", fOrigin: "Largo, MD", fVendor: "", fPay: ""} {
		m.setFocus(field)
		m.originSuggest = "Largo, MD" // set after the move: leaving Vendor works it out from the vendor
		if got := m.ghostFor(field); got != want {
			t.Errorf("field %d with the cursor: %q, want %q", field, got, want)
		}
	}
	m.setFocus(fPay)
	if m.ghostFor(fFit) != "" {
		t.Error("a field without the cursor suggests")
	}
	// Tab takes each one.
	for field, want := range map[int]string{fFit: "easy", fPickups: "n", fOrigin: "Largo, MD"} {
		m = newModel(Store{})
		m.setFocus(field)
		m.originSuggest = "Largo, MD"
		if !m.acceptSuggestion() || m.inputs[field].Value() != want {
			t.Errorf("Tab on field %d gave %q, want %q", field, m.inputs[field].Value(), want)
		}
	}
}
