// The Vehicles screen (C in the table): the list of vehicles with the active one marked, and the form that adds or edits one.
// The active vehicle sets the limits the fit alerts use (vehicle.go), so changing it, or editing it, re-checks every route.
// Sizes and weights are typed in the Units setting's unit (x switches it), or with a suffix (1500mm, 400kg).

package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The vehicle form's fields, in order.
const (
	vfYear = iota
	vfMake
	vfModel
	vfName
	vfHeight
	vfWidth
	vfDepth
	vfPayload
	vfDriver
	vfNote
	numVehicleFields
)

var vehicleFieldLabels = [numVehicleFields]string{"Year", "Make", "Model", "Name", "Cargo height", "Cargo width", "Cargo depth", "Payload", "Driver", "Note"}

// vehicleHints say what goes in a field, in the empty field.
var vehicleHints = [numVehicleFields]string{
	"2013", "Toyota", "Prius v", "blank = year make model",
	"the cargo box, in any order", "the longest side is the longest item", "e.g. 31 in or 80cm",
	"the door plaque's limit, people and cargo", "blank = 175 lb", "where these numbers came from",
}

// vehiclesView is the Vehicles screen's state.
type vehiclesView struct {
	sel       int
	editing   bool // the form is open
	adding    bool // the form is for a new vehicle
	inputs    []textinput.Model
	focus     int
	confirm   bool   // asking whether to delete the selected vehicle
	err       string // why a vehicle was not saved
	lookupErr string // why the model lookup failed (vehiclelookup.go)
}

// openVehicles shows the screen with the active vehicle selected.
func (m model) openVehicles() (tea.Model, tea.Cmd) {
	m.vehView = vehiclesView{}
	for i, v := range m.vehicles {
		if v.Active {
			m.vehView.sel = i
		}
	}
	m.mode = modeVehicles
	return m, nil
}

// lengthInput and weightInput are a size or a weight as typed in the Units setting's unit: blank for 0.
func lengthInput(in float64, u UnitSystem) string {
	switch {
	case in <= 0:
		return ""
	case u == UnitsMetric:
		return strconv.FormatFloat(float64(int(in*cmPerInch+0.5)), 'f', -1, 64)
	}
	return trimNum(in, 1)
}

func weightInput(lb float64, u UnitSystem) string {
	switch {
	case lb <= 0:
		return ""
	case u == UnitsMetric:
		return trimNum(lb*kgPerLb, 1)
	}
	return trimNum(lb, 1)
}

// vehicleInputs is the form's inputs, filled from v.
func vehicleInputs(v Vehicle, u UnitSystem) []textinput.Model {
	vals := [numVehicleFields]string{
		"", v.Make, v.Model, v.Name,
		lengthInput(v.CargoH, u), lengthInput(v.CargoW, u), lengthInput(v.CargoD, u),
		weightInput(v.PayloadLb, u), weightInput(v.DriverLb, u), v.Note,
	}
	if v.Year > 0 {
		vals[vfYear] = strconv.Itoa(v.Year)
	}
	in := make([]textinput.Model, numVehicleFields)
	for i := range in {
		t := textinput.New()
		unit := ""
		switch i {
		case vfHeight, vfWidth, vfDepth:
			unit = " " + u.Length()
		case vfPayload, vfDriver:
			unit = " " + u.Weight()
		}
		t.Prompt = fmt.Sprintf("%-18s", vehicleFieldLabels[i]+unit)
		t.Placeholder = vehicleHints[i]
		t.CharLimit, t.Width = 40, 30
		if i == vfYear {
			t.CharLimit, t.Width = 4, 4
		}
		if i == vfNote {
			t.CharLimit, t.Width = 120, 60
		}
		t.PromptStyle, t.PlaceholderStyle = dimStyle, hintStyle
		t.SetValue(vals[i])
		in[i] = t
	}
	return in
}

// vehicleFromInputs reads the form; editing keeps the vehicle's Active flag.
func (m model) vehicleFromInputs(in []textinput.Model, active bool) (Vehicle, error) {
	val := func(i int) string { return strings.TrimSpace(in[i].Value()) }
	v := Vehicle{Make: val(vfMake), Model: val(vfModel), Name: val(vfName), Note: val(vfNote), Active: active}
	if y := val(vfYear); y != "" {
		n, err := strconv.Atoi(y)
		if err != nil || n < 1900 || n > 2100 {
			return v, fmt.Errorf("year must be four digits, like 2013")
		}
		v.Year = n
	}
	u := m.settings.Units
	for _, f := range []struct {
		field int
		dst   *float64
		parse func(s, what string, u UnitSystem) (float64, error)
	}{
		{vfHeight, &v.CargoH, ParseLength}, {vfWidth, &v.CargoW, ParseLength}, {vfDepth, &v.CargoD, ParseLength},
		{vfPayload, &v.PayloadLb, ParseWeight}, {vfDriver, &v.DriverLb, ParseWeight},
	} {
		if val(f.field) == "" {
			continue
		}
		var err error
		if *f.dst, err = f.parse(val(f.field), strings.ToLower(vehicleFieldLabels[f.field]), u); err != nil {
			return v, err
		}
	}
	return v, v.Validate()
}

// setVehicles keeps the list: saves it, and makes the active vehicle the one the fit alerts use.
func (m *model) setVehicles(list []Vehicle) error {
	list = NormaliseVehicles(list)
	if err := m.store.SaveVehicles(list); err != nil {
		return err
	}
	m.vehicles = list
	m.settings.Vehicle = ActiveVehicle(list)
	return nil
}

// reformatUnits rewrites the form's weight and size fields from one Units setting to the other, so what is typed keeps its value.
func (m *model) reformatUnits(old, next UnitSystem) {
	for _, f := range []struct {
		field int
		parse func(s, what string, u UnitSystem) (float64, error)
		show  func(float64, UnitSystem) string
	}{{fHeaviest, ParseWeight, weightInput}, {fTotalLb, ParseWeight, weightInput}, {fMaxDim, ParseLength, lengthInput}} {
		text := strings.TrimSpace(m.inputs[f.field].Value())
		if text == "" {
			continue
		}
		if v, err := f.parse(text, "", old); err == nil {
			m.inputs[f.field].SetValue(f.show(v, next))
		}
	}
}

func (m model) updateVehicles(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	v := &m.vehView
	if v.editing {
		return m.updateVehicleForm(key)
	}
	if v.confirm {
		switch key.String() {
		case "y", "Y":
			list := append(append([]Vehicle(nil), m.vehicles[:v.sel]...), m.vehicles[v.sel+1:]...)
			if err := m.setVehicles(list); err != nil {
				v.err = err.Error()
			}
			v.sel = min(v.sel, len(m.vehicles)-1)
		}
		v.confirm = false
		return m, nil
	}
	v.err = ""
	switch key.String() {
	case "esc", "q", "C":
		m.enterCommandMode()
	case "up", "k":
		v.sel = max(v.sel-1, 0)
	case "down", "j":
		v.sel = min(v.sel+1, len(m.vehicles)-1)
	case "enter", "u": // make it the active one
		list := append([]Vehicle(nil), m.vehicles...)
		for i := range list {
			list[i].Active = i == v.sel
		}
		if err := m.setVehicles(list); err != nil {
			v.err = err.Error()
		} else {
			m.status = info(m.vehicles[v.sel].DisplayName() + " is the active vehicle")
		}
	case "a":
		v.editing, v.adding, v.focus, v.inputs = true, true, 0, vehicleInputs(Vehicle{}, m.settings.Units)
		return m, v.inputs[0].Focus()
	case "e":
		v.editing, v.adding, v.focus, v.inputs = true, false, 0, vehicleInputs(m.vehicles[v.sel], m.settings.Units)
		return m, v.inputs[0].Focus()
	case "d":
		if len(m.vehicles) < 2 {
			v.err = "the last vehicle cannot be deleted: add another first"
		} else {
			v.confirm = true
		}
	case "x": // the other units, for this screen and the form's weights and sizes
		old := m.settings.Units
		m.settings.Units = old.Next()
		m.reformatUnits(old, m.settings.Units)
		m.setPrompts()
		if err := m.store.SaveSettings(m.settings); err != nil {
			v.err = err.Error()
		}
	}
	return m, nil
}

func (m model) updateVehicleForm(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	v := &m.vehView
	move := func(to int) (tea.Model, tea.Cmd) {
		left := v.focus
		v.inputs[v.focus].Blur()
		v.focus = (to + numVehicleFields) % numVehicleFields
		cmd := v.inputs[v.focus].Focus()
		if left == vfYear || left == vfMake { // a year and a make are enough to ask which models there were
			cmd = tea.Batch(cmd, m.lookupModels())
		}
		return m, cmd
	}
	switch key.String() {
	case "esc":
		v.editing, v.err = false, ""
		return m, nil
	case "tab", "down":
		return move(v.focus + 1)
	case "shift+tab", "up":
		return move(v.focus - 1)
	case "enter", "ctrl+s":
		if key.String() == "enter" && v.focus < numVehicleFields-1 {
			return move(v.focus + 1)
		}
		active := !v.adding && m.vehicles[v.sel].Active
		nv, err := m.vehicleFromInputs(v.inputs, active)
		if err != nil {
			v.err = err.Error()
			return m, nil
		}
		list := append([]Vehicle(nil), m.vehicles...)
		if v.adding {
			list = append(list, nv)
			v.sel = len(list) - 1
		} else {
			list[v.sel] = nv
		}
		if err := m.setVehicles(list); err != nil {
			v.err = err.Error()
			return m, nil
		}
		v.editing, v.err = false, ""
		m.status = info(nv.DisplayName() + " saved")
		return m, nil
	}
	var cmd tea.Cmd
	v.inputs[v.focus], cmd = v.inputs[v.focus].Update(key)
	return m, cmd
}

// vehicleLimits is what a vehicle takes, as a line: the longest item, the cargo weight and the items, in both units.
func vehicleLimits(v Vehicle, u UnitSystem) string {
	var parts []string
	if long := v.LongestIn(); long > 0 {
		parts = append(parts, "longest item "+LengthText(long, u, false))
	}
	if v.PayloadLb > 0 {
		parts = append(parts, "cargo "+WeightText(v.CargoLb(), u, false))
	}
	if v.BoxVolume() > 0 {
		parts = append(parts, fmt.Sprintf("about %d boxed items", v.MaxItems()))
	}
	if len(parts) == 0 {
		return "no cargo box or payload given: lengths and weights are not checked"
	}
	return strings.Join(parts, " · ")
}

func (m model) vehiclesScreen() string {
	v := m.vehView
	var b strings.Builder
	b.WriteString(titleStyle.Render("Vehicles") + dimStyle.Render(" · units "+m.settings.Units.String()+" · the active vehicle (●) is the one a route's size and weight are checked against") + "\n\n")
	if v.editing {
		title := "Edit " + m.vehicles[v.sel].DisplayName()
		if v.adding {
			title = "Add a vehicle"
		}
		b.WriteString(valueStyle.Render(title) + "\n")
		for _, in := range v.inputs {
			b.WriteString("  " + in.View() + "\n")
		}
		if hint, warn := m.modelHint(); hint != "" {
			style := dimStyle
			if warn {
				style = warnStyle
			}
			b.WriteString("\n" + style.Render("  "+hint) + "\n")
		}
		if nv, err := m.vehicleFromInputs(v.inputs, false); err == nil {
			b.WriteString("\n" + dimStyle.Render("  "+nv.DisplayName()+": "+vehicleLimits(nv, m.settings.Units)) + "\n")
			if nv.PayloadLb > 0 {
				driver := "the default driver"
				if nv.DriverLb > 0 {
					driver = "your driver"
				}
				b.WriteString(dimStyle.Render(fmt.Sprintf("  cargo is the payload less %s (%s)", driver, WeightText(nv.Driver(), m.settings.Units, false))) + "\n")
			}
		}
		if v.err != "" {
			b.WriteString("\n" + warnStyle.Render("  "+v.err) + "\n")
		}
		return b.String()
	}
	for i, veh := range m.vehicles {
		mark := "  "
		if veh.Active {
			mark = "● "
		}
		line := fmt.Sprintf("%s%-28s %s", mark, veh.DisplayName(), vehicleLimits(veh, m.settings.Units))
		if i == v.sel {
			line = lipgloss.NewStyle().Reverse(true).Render(line)
		}
		b.WriteString(line + "\n")
	}
	if sel := m.vehicles[min(v.sel, len(m.vehicles)-1)]; sel.Note != "" {
		b.WriteString("\n" + dimStyle.Render("  "+sel.Note) + "\n")
	}
	switch {
	case v.confirm:
		b.WriteString("\n" + warnStyle.Render("  Delete "+m.vehicles[v.sel].DisplayName()+"? y to delete, any other key to keep it") + "\n")
	case v.err != "":
		b.WriteString("\n" + warnStyle.Render("  "+v.err) + "\n")
	}
	return b.String()
}
