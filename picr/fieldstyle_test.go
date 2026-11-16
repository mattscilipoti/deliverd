// Tests for how the form's fields look: values bold, hints italic sea green, suggestions italic teal,
// and a suggestion turning into an ordinary bold value once Tab takes it or the user types over it.

package main

import (
	"strings"
	"testing"

	"github.com/mattn/go-runewidth"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

const (
	italicHint    = "\x1b[3;38;5;65m" // italic sea green
	italicSuggest = "\x1b[3;38;5;30m" // italic teal
	boldValue     = "\x1b[1m"
)

// originLine is the form's line with the Origin field, drawn with colours.
func originLine(t *testing.T, m model) string {
	t.Helper()
	for _, l := range strings.Split(m.formView(), "\n") {
		if i := strings.Index(l, "Origin"); i >= 0 {
			return l[i:]
		}
	}
	t.Fatal("no Origin line")
	return ""
}

func TestFieldValuesAreBoldHintsItalicSeaGreenAndSuggestionsItalicSlateBlue(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	m := newVendorModel(t) // Walmart from Bowie, so Origin suggests Bowie
	m.inputs[fPay].SetValue("45")
	m.setFocus(fOrigin)
	view := m.formView()
	if !strings.Contains(view, boldValue+"45") {
		t.Errorf("a value is bold: %q", view)
	}
	if !strings.Contains(view, italicHint+"how many") && !strings.Contains(view, italicHint+"h") {
		t.Errorf("a hint is italic sea green: %q", view)
	}
	line := originLine(t, m)
	if !strings.Contains(line, italicSuggest+"owie, MD") || strings.Contains(line, italicHint+"owie") {
		t.Errorf("the suggestion in Origin is italic teal, not the hint's look: %q", line)
	}

	// Tab takes it: it is an ordinary bold value now.
	m = press(m, tea.KeyTab)
	line = originLine(t, m)
	if !strings.Contains(line, boldValue+"Bowie, MD") || strings.Contains(line, italicSuggest+"Bowie") {
		t.Errorf("a taken suggestion is a bold value: %q", line)
	}

	// Typing over it: the typed letters are bold and only the rest of the place is a suggestion.
	m = newVendorModel(t)
	m.setFocus(fOrigin)
	m = typeInto(m, "La")
	line = originLine(t, m)
	if !strings.Contains(line, boldValue+"La") || !strings.Contains(line, italicSuggest+"go, MD") {
		t.Errorf("typed text is bold and the completion italic teal: %q", line)
	}
}

func TestTheSecondColumnStaysPutWhateverIsTypedOrSuggestedInTheFirst(t *testing.T) {
	m := newVendorModel(t)
	m.history.Record(Route{Vendor: "Walmart Supercenter at Glen Burnie Town Center Extra Long Name", Origin: "Largo, MD"}, nil, posted)
	m.suggestFields()
	m.setFocus(fVendor)
	column := func() int {
		for _, l := range strings.Split(plainText(m.formView()), "\n") {
			if strings.Contains(l, "Vendor") {
				return runewidth.StringWidth(l[:strings.Index(l, "Origin")]) // in cells, not bytes
			}
		}
		return -1
	}
	want := column()
	if want < 0 {
		t.Fatal("no Origin column")
	}
	for _, typed := range []string{"W", "a", "l", "m", "art Supercenter at Glen Burnie Town Center Extra Long Name And More"} {
		m = typeInto(m, typed)
		if got := column(); got != want {
			t.Errorf("after typing %q the Origin column moved from %d to %d", typed, want, got)
		}
	}
}

func TestOriginShowsItsHintUntilYouTabInThenTheSuggestionWithATabCueInTheHintColour(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	m := newVendorModel(t) // Walmart from Bowie: Origin suggests Bowie
	m.setFocus(fVendor)
	line := originLine(t, m)
	if strings.Contains(plainText(line), "Bowie") || !strings.Contains(plainText(line), "city, ST") {
		t.Errorf("before you tab in, Origin shows its hint: %q", plainText(line))
	}
	m.setFocus(fOrigin)
	line = originLine(t, m)
	if !strings.Contains(plainText(line), "Bowie, MD   "+TabCue) {
		t.Fatalf("with the cursor in, the suggestion and the cue follow it closely: %q", plainText(line))
	}
	if !strings.Contains(line, italicSuggest+"owie, MD") || !strings.Contains(line, italicHint+TabCue) {
		t.Errorf("the suggestion is italic teal and the cue the hint's italic sea green: %q", line)
	}
	// Tab takes the suggestion; the cue goes with it, and it is not part of the value.
	m = press(m, tea.KeyTab)
	if got := m.inputs[fOrigin].Value(); got != "Bowie, MD" {
		t.Errorf("value = %q", got)
	}
	if strings.Contains(plainText(originLine(t, m)), TabCue) {
		t.Errorf("no cue once it is taken")
	}
}

func TestEverySuggestionTabWouldTakeHasTheCueAndNothingElseDoes(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	m := newVendorModel(t)
	m.history.Record(Route{Vendor: "Walmart Supercenter", Origin: "Largo, MD"}, nil, posted)
	m.suggestFields()
	m.setFocus(fVendor)
	m = typeInto(m, "Wal")
	vendorLine := func(m model) string {
		for _, l := range strings.Split(m.formView(), "\n") {
			if i := strings.Index(l, "Vendor"); i >= 0 {
				return l[i:]
			}
		}
		t.Fatal("no Vendor line")
		return ""
	}
	line := vendorLine(m)
	if !strings.Contains(plainText(line), "Walmart   "+TabCue) || !strings.Contains(line, italicHint+TabCue) {
		t.Errorf("the rest of a typed name has the cue, in the hint's look: %q", line)
	}
	// Typing in Origin starts the ordinary suggestions, with the cue.
	m2 := newVendorModel(t)
	m2.setFocus(fOrigin)
	m2 = typeInto(m2, "L")
	if !strings.Contains(plainText(originLine(t, m2)), "Largo, MD   "+TabCue) {
		t.Errorf("a typed place has the cue: %q", plainText(originLine(t, m2)))
	}
	// Once Tab has taken it there is nothing left to take.
	m = press(m, tea.KeyTab)
	if got := m.inputs[fVendor].Value(); got != "Walmart Supercenter" && got != "Walmart" {
		t.Fatalf("Tab takes it: %q", got)
	}
	if strings.Contains(plainText(vendorLine(m)), TabCue) {
		t.Errorf("no cue once it is taken: %q", plainText(vendorLine(m)))
	}
	// A field that does not have the keys shows no cue, nor does the table's form read-out.
	m = newVendorModel(t)
	m.setFocus(fVendor)
	m = typeInto(m, "Wal")
	m.enterCommandMode()
	if strings.Contains(plainText(m.formView()), TabCue) {
		t.Errorf("no cue in the table")
	}
}

// visibleBold reports, for each visible character of the first line with label in it, whether it was drawn bold.
func visibleBold(line string) (chars []rune, bold []bool) {
	on := false
	for i := 0; i < len(line); i++ {
		if line[i] == 0x1b && i+1 < len(line) && line[i+1] == '[' {
			j := strings.IndexByte(line[i:], 'm')
			if j < 0 {
				break
			}
			for _, p := range strings.Split(line[i+2:i+j], ";") {
				switch p {
				case "0":
					on = false
				case "1":
					on = true
				}
			}
			i += j
			continue
		}
		r := []rune(line[i:])[0]
		chars, bold = append(chars, r), append(bold, on)
		i += len(string(r)) - 1
	}
	return chars, bold
}

func TestAHighlightedRoutesVendorIsBoldThroughoutAndNeverCarriesAStrayCompletion(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	for _, tc := range []struct{ typed, vendor string }{
		{"S", "Southwest BWI"}, // the cursor was left after one character: the next must not lose its bold
		{"Uha", "Uhaul"},       // and the suggestion for what was typed must not tail the loaded value ("Uhaulrt")
	} {
		m := newModel(Store{Dir: t.TempDir()})
		m.history.Record(Route{Vendor: "Southwest Airlines"}, nil, posted)
		m.history.Record(Route{Vendor: "Uhaulrt"}, nil, posted)
		m.suggestFields()
		m.setFocus(fVendor)
		m = typeInto(m, tc.typed)
		m.routes = []Route{{Fit: FitEasy, Pay: 40, Miles: 10, Duration: 3600e9, Deliveries: 2, Vendor: tc.vendor, PostedAt: posted}}
		m.enterCommandMode()
		var line string
		for _, l := range strings.Split(m.formView(), "\n") {
			if strings.Contains(l, "Vendor") {
				line = l[strings.Index(l, "Vendor"):]
			}
		}
		chars, bold := visibleBold(line)
		text := string(chars)
		at := strings.Index(text, tc.vendor)
		if at < 0 {
			t.Fatalf("%q: no vendor in %q", tc.typed, text)
		}
		for k, r := range []rune(tc.vendor) {
			if !bold[len([]rune(text[:at]))+k] {
				t.Errorf("%q: the character %q of %q is not bold: %q", tc.typed, r, tc.vendor, line)
			}
		}
		if rest := strings.TrimSpace(text[at+len(tc.vendor):]); strings.HasPrefix(rest, "rt") || strings.Contains(line, italicSuggest) {
			t.Errorf("%q: a stray suggestion after the value: %q", tc.typed, line)
		}
	}
}

func TestTheCostsScreenHasALabelledHintForEachHomeField(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	for field, c := range map[int]struct{ name, how string }{
		4: {"state", "EIA gas-price region"},
		5: {"city", "smallest of your address, ZIP and city"},
		6: {"ZIP", "offline in the Census ZIP table"},
		7: {"address", "beats the ZIP and city"},
	} {
		m := newModel(Store{})
		m.beginCosts()
		m.costFocus = field
		hint := m.costDetail(field)
		if hint == "" {
			t.Fatalf("field %d has no hint", field)
		}
		first := strings.Split(hint, "\n")[0]
		if !strings.HasPrefix(first, HintLabel+"  ") {
			t.Errorf("%s: the label is in the text colour, with no style before it: %q", c.name, first)
		}
		chars, bold := visibleBold(first)
		text := string(chars)
		at := strings.Index(text, c.name)
		if at < 0 || !strings.HasPrefix(text, HintLabel) {
			t.Fatalf("%s: label and name in %q", c.name, text)
		}
		for k := range []rune(c.name) {
			if !bold[len([]rune(text[:at]))+k] {
				t.Errorf("%s: the field name is bold", c.name)
			}
		}
		for k := 0; k < len([]rune(HintLabel)); k++ {
			if bold[k] {
				t.Errorf("%s: the label is not bold", c.name)
			}
		}
		if !strings.Contains(first, "38;5;65") {
			t.Errorf("%s: the content is in the hint colour: %q", c.name, first)
		}
		if flat := strings.Join(strings.Fields(plainText(hint)), " "); !strings.Contains(flat, c.how) {
			t.Errorf("%s: the hint says how it is used (%q): %q", c.name, c.how, flat)
		}
		// It is on the screen only while that field has the cursor, and fits 80 columns.
		if !strings.Contains(plainText(m.costsView()), HintLabel+"  ") {
			t.Errorf("%s: the hint is on the costs screen", c.name)
		}
		for _, l := range strings.Split(plainText(hint), "\n") {
			if w := lipgloss.Width(l); w > hintWidth {
				t.Errorf("%s: %d cells wide: %q", c.name, w, l)
			}
		}
	}
	m := newModel(Store{})
	m.beginCosts()
	m.costFocus = firstSecretField // the EIA key
	if m.costDetail(firstSecretField) != "" {
		t.Errorf("a field with no hint shows none")
	}
}
