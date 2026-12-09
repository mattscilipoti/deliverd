// Checking a home address before it is saved, without leaving the costs screen. A street address is the most
// exact home, but the map may file it under another locality than the mailing city (found by the state and
// ZIP instead of the city), find only the street and not the house, or not find it at all (home is then the
// city or ZIP). When you press Enter on the last field with a changed home that has an address, picr looks it
// up if that is not done (waiting on the screen), and if the match is doubtful it keeps you on the costs
// screen, under the fields and the lookup you were just reading, with the map's own name for what it found and
// the choice: y keeps the address, n removes it and saves, Esc goes on editing.

package main

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// HouseRank is the map's place_rank for a building or a house number; a lower one is a street or an area.
const HouseRank = 30

// homeLookupKey names a home for the lookup shown on the costs screen.
func homeLookupKey(pl Place) string { return pl.Street + "|" + pl.City + "|" + pl.Zip }

// homeAddressDoubt says why the home's address deserves a look, or "" when it was found as typed, at a house
// (or there is no address, or nothing could be looked up at all). label is what the map called what it found.
func homeAddressDoubt(res Resolution, pl Place) (label, why string) {
	if strings.TrimSpace(pl.Street) == "" || res.Used < 0 {
		return "", ""
	}
	c := res.Candidates[res.Used]
	if c.Kind != "Address" {
		return "", "the map could not find that address, so home would be the " + strings.ToLower(c.Kind) + "'s centre"
	}
	label = c.Point.Label
	qs := addressQueries(pl)
	switch {
	case len(qs) > 0 && c.Text != qs[0]:
		return label, "found without the city, by state and ZIP"
	case c.Point.Rank > 0 && c.Point.Rank < HouseRank:
		return label, "the map has the street but not that house number"
	}
	return "", ""
}

// homeGate runs before the costs are saved. It says whether saving can go on; when not, it has either started
// the lookup of the home and will go on when it lands (savePending), or put the question up (costsAsk).
func (m *model) homeGate() (proceed bool, cmd tea.Cmd) {
	typed := m.homeInputs()
	if m.travel == nil || typed.Street == "" || typed.String() == m.settings.Home().String() {
		return true, nil // no address, or nothing changed: as before
	}
	if _, ok := m.travel.(Explainer); !ok {
		return true, nil
	}
	if m.homeKey != homeLookupKey(typed) {
		m.savePending = true
		return false, m.startHomeLookup(typed)
	}
	if m.homeBusy {
		m.savePending = true
		return false, nil
	}
	if _, why := homeAddressDoubt(m.homeRes, typed); why != "" && !m.homeAck[typed.String()] {
		m.costsAsk = true
		return false, nil
	}
	return true, nil
}

// updateCostsAsk handles the keys while the question is up: y keeps the address, n removes it, Esc goes back
// to editing; saving goes on after y and n.
func (m model) updateCostsAsk(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "y":
		if m.homeAck == nil {
			m.homeAck = map[string]bool{}
		}
		m.homeAck[m.homeInputs().String()] = true
	case "n":
		m.costInputs[7].SetValue("")
	case "esc":
		m.costsAsk = false
		return m, nil
	default:
		return m, nil
	}
	m.costsAsk = false
	return m.updateCosts(tea.KeyMsg{Type: tea.KeyEnter})
}

// homeAskView is what the costs screen shows under the lookup while the question is up, or while it waits for
// the lookup to land.
func (m model) homeAskView() string {
	switch {
	case m.costsAsk:
		label, why := homeAddressDoubt(m.homeRes, m.homeInputs())
		var b strings.Builder
		b.WriteString(warnStyle.Render("⚠ Check the home address: "+why) + "\n")
		if strings.TrimSpace(label) != "" {
			b.WriteString("  " + warnStyle.Render("The map matched: "+label) + "\n")
		}
		b.WriteString("  " + dimStyle.Render("y keeps the address   n removes it and saves   Esc goes back to editing") + "\n")
		return b.String()
	case m.savePending:
		return dimStyle.Render(fmt.Sprintf("Checking the home address before saving (any key stops waiting)…")) + "\n"
	}
	return ""
}
