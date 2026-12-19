// The Bubble Tea model: the route form, command mode, the costs, filter and help screens, key
// handling, and drawing the table, notes and footer.

package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

var (
	titleStyle  = lipgloss.NewStyle().Bold(true)
	dimStyle    = lipgloss.NewStyle().Faint(true)
	okStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Bold(true)
	badStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
	warnStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	reviewStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true) // yellow: worth a look (an alert, a count over ManyDeliveries)
	rankStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))          // gray: the net $/hr rank
	selStyle    = lipgloss.NewStyle().Reverse(true)

	// The form's fields: what is in a field is bold; a hint (what an empty field expects) is italic sea green;
	// a suggestion (the gray text in an empty Origin, and the rest of a place or name as you type it) is italic
	// teal. A suggestion becomes an ordinary bold value once Tab takes it or you type over it.
	valueStyle   = lipgloss.NewStyle().Bold(true)
	hintStyle    = lipgloss.NewStyle().Italic(true).Foreground(lipgloss.Color(HintColour))
	suggestStyle = lipgloss.NewStyle().Italic(true).Foreground(lipgloss.Color(SuggestColour))

	offeredStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("33")).Bold(true)  // blue: a bid you offered
	acceptedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Bold(true)  // bright green: a bid that was accepted
	unsureStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("201")).Bold(true) // magenta: a fit that is not known
	deniedStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("167")).Bold(true) // soft red: a bid that was denied
	checkStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("178")).Bold(true) // gold: too much money, so check it
)

// TabCue follows a suggestion in the field that has the cursor (Origin's gray one, or the rest of a name or place as you type it), to say Tab takes it; it is a hint, so it has the
// hint's look.
const TabCue = "⇥"

// The 256-colour codes of a field's hint (sea green) and a suggestion (teal); tools/colors.sh lists them.
const (
	HintColour    = "65"
	SuggestColour = "30"
)

// Form field positions. Carrier is first and Vendor next; `a` starts a new route on Vendor.
const (
	fCarrier = iota
	// The bid flags follow Carrier in the Tab order and are drawn after its value. Space toggles one; b, B and z set them from the table.
	fBidOffered
	fBidAccepted // and the bid was accepted
	fBidDenied   // or denied, never both
	fVendor
	fPay
	fMiles
	fDuration
	fDeliveries
	fFit          // required: easy, tight, no or unsure
	fFitConfirmed // a flag, drawn after the Fit value: when the fit was confirmed
	fPickups
	fOrigin
	fDestination
	fItems
	fHeaviest
	fTotalLb
	fMaxDim
	fPosted // when it was posted, and when it closed: top of the third column, so Tab reaches them after Max dim
	fClosed
	fFromHome // the drive from home to the origin: miles and time together
	fToHome   // the drive from the destination home
	fHome     // read-only: your home as configured on the costs screen, with an icon for how exactly it was located
	fHere     // where you are now: kept locally until you change it, never saved with a set (here.go)
	fFromHere // read-only: the drive from Here to the origin, measured by h for the highlighted row
	fToHere   // read-only: the drive from the destination to Here
	fNotes    // free text, drawn on a line of its own under the columns
	numFields
)

// isRequired says whether field i must be filled in: pay, miles, time, deliveries and fit, and Posted
// (which fills itself in).
func isRequired(i int) bool { return i >= fPay && i <= fFit || i == fPosted }

// InfoMark (ⓘ, circled i, U+24D8) starts a message that is for your information rather than a report on what you
// just did: the empty-table hint, the home lookup, travel lookups, where you are. It is one cell wide in the terminal and
// in the width count (the circled information source 🛈 it replaced was drawn two cells wide and counted as one).
const InfoMark = "ⓘ"

// info marks s as such a message.
func info(s string) string { return InfoMark + " " + s }

// infoStyle draws the mark in bold bright blue, to stand out in a screen of text.
var infoStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))

// styled renders s in base, with each info mark drawn in infoStyle. The text is cut at the marks
// and drawn in pieces, because a styled mark inside a styled string would end the base colour early.
func styled(base lipgloss.Style, s string) string {
	parts := strings.Split(s, info(""))
	for i := range parts {
		if parts[i] != "" {
			parts[i] = base.Render(parts[i])
		}
	}
	return strings.Join(parts, infoStyle.Render(InfoMark+" "))
}

// RequiredMark follows the label of a field that must be filled in, dimmed.
// Unicode has no superscript asterisk, so this small high ring stands in.
const RequiredMark = "˚"

// setPrompts gives each field its label, padded to 13 cells: the label dim, then
// the ring if the field is required, then dim dot leaders out to the value.
func (m *model) setPrompts() {
	for i := range m.inputs {
		label, mark := fieldLabel(i, m.settings.Units), ""
		used := runewidth.StringWidth(label)
		if isRequired(i) {
			mark = dimStyle.Render(RequiredMark)
			used += runewidth.StringWidth(RequiredMark)
		}
		pad := strings.Repeat(" ", 13-used)
		if 13-used >= 2 {
			pad = " " + dimStyle.Render(strings.Repeat("·", 13-used-1))
		}
		m.inputs[i].Prompt = dimStyle.Render(label) + mark + pad
	}
}

// promptWithMark is field i's prompt with an icon just after the label, in the room the leader dots leave: the label
// (and the required mark), a space, the icon, then the dots, as wide as setPrompts makes the prompt (13 cells).
func promptWithMark(i int, icon string, u UnitSystem) string {
	label, mark := fieldLabel(i, u), ""
	used := runewidth.StringWidth(label)
	if isRequired(i) {
		mark = dimStyle.Render(RequiredMark)
		used += runewidth.StringWidth(RequiredMark)
	}
	if icon == "" {
		return dimStyle.Render(label) + mark + strings.Repeat(" ", 13-used)
	}
	used += 1 + lipgloss.Width(icon)
	pad := strings.Repeat(" ", max(13-used, 0))
	if 13-used >= 2 {
		pad = " " + dimStyle.Render(strings.Repeat("·", 13-used-1))
	}
	return dimStyle.Render(label) + mark + " " + icon + pad
}

// promptMarkBeforeValue is field i's prompt with an icon in the room the leader dots leave, just before the value:
// the label, a space, dots, the icon, one more dot (as wide as setPrompts makes the prompt, 13 cells).
func promptMarkBeforeValue(i int, icon string, u UnitSystem) string {
	label, mark := fieldLabel(i, u), ""
	used := runewidth.StringWidth(label) + lipgloss.Width(icon) + 2 // the label, a space, the icon and the dot after it
	if isRequired(i) {
		mark = dimStyle.Render(RequiredMark)
		used += runewidth.StringWidth(RequiredMark)
	}
	dots := max(13-used, 0)
	return dimStyle.Render(label) + mark + " " + dimStyle.Render(strings.Repeat("·", dots)) + icon + dimStyle.Render("·")
}

// fieldLabel is the label of field i: the weights and the size are in the Units setting's unit ("Total kg", "Max dim cm").
func fieldLabel(i int, u UnitSystem) string {
	if u != UnitsMetric {
		return fieldLabels[i]
	}
	switch i {
	case fHeaviest:
		return "Heaviest kg"
	case fTotalLb:
		return "Total kg"
	case fMaxDim:
		return "Max dim cm"
	}
	return fieldLabels[i]
}

var fieldLabels = [numFields]string{
	"Carrier", "Offered", "Accepted", "Denied", "Vendor", "Pay $", "Miles", "Duration", "Deliveries", "Fit", "Confirmed", "Multi-pickup", "Origin", "Destination",
	"Items", "Heaviest lb", "Total lb", "Max dim in", "Posted", "Closed", "From home", "To home", "Home", "Here", "From here", "To here", "Notes",
}

var fieldHints = [numFields]string{
	"Roadie, DoorDash", "", "", "", "Walmart, CVS, Petco",
	"4550, 45.50, $45.50", "", "1h:30m, 1 30, 90m, 90", "", "e/t/n/?", "when checked", "y, n",
	"city, ST", "city, ST",
	"how many", "45, 45lb, 20kg", "310, 310lb, 140kg",
	"52, 52in, 132cm", "15:45, 11/2 3:45pm", "blank=open; ^x=now", "8.5 1:05, 8.5mi 65m", "8.5 1:05, 8.5mi 65m", "set on the costs screen (g)", "where you are now", "measured from Here", "measured from Here", "anything to remember",
}

type mode int

const (
	modeForm     mode = iota // typing a route
	modeCommand              // inputs blurred; single-key commands active
	modeSave                 // typing a name to save the routes under
	modeFilter               // typing how recently a route must have been posted to show
	modeSearch               // typing a search: words, numbers, from:, to:, vendor:
	modeCosts                // editing mpg, gas price and the IRS rate
	modeOpen                 // choosing a saved set to open
	modeConfirm              // waiting for y/n
	modeHelp                 // showing the ? screen
	modePalette              // choosing a command by name
	modeClose                // typing when a route stopped being available
	modeBid                  // typing when a bid was offered or accepted
	modeCompare              // two routes side by side
	modeAnalysis             // the analysis of every saved offer (analysis_ui.go)
	modeVehicles             // the vehicles: which is active, and adding and editing them (vehicles_ui.go)
)

type model struct {
	// The origin and vendor of the last route added, which a new form starts with: several in a row
	// are often from one vendor. prefilled marks a field still holding that, which typing replaces.
	lastOrigin, lastVendor  string
	entered                 Route           // the route the form just added or updated, for saying what an autosave saved
	enteredAt               int             // its number in the set (from 1)
	flash                   int             // frames of the autosave indicator's flash left
	flashTicking            bool            // the flash clock is running: a new flash rides on it, not on a clock of its own
	flashTickAt             time.Time       // when the flash clock last ticked or was started, to restart one that was lost
	flashAsk                bool            // a flash was just started: the clock for it is not yet
	alertsInPanel           bool            // the table leaves the alerts to the panel's Alerts tab (set for the screen, not the tests)
	added                   addedAlerts     // the alerts about the route just added, after the Alerts count
	saidNoHome              bool            // the "set your home" note has been shown
	undoStack               []undoEntry     // the routes before each saved action, newest last (undo.go)
	keyChecking             int             // saved keys still being checked: the costs screen stays up until they are
	keyFailed               bool            // one of them was rejected or could not be checked
	keyLine                 string          // what the check said, shown on the costs screen
	costsAsk                bool            // the costs screen is asking whether to keep a loosely matched home address
	savePending             bool            // Enter was pressed on the costs screen; saving waits for the home lookup
	homeAck                 map[string]bool // home addresses you said y to, so they are not asked about again
	originSuggest           string          // the origin shown gray in an empty Origin field, taken (and saved) only by Tab
	gigs                    *GigLog         // the exchange file for accepted gigs, nil when off
	gigNote                 string          // what the exchange file last said, until it is put on the status line
	askedHome               map[string]bool // drive-home lookups sent (in flight, done or failed), by destination
	hiddenAdded             bool            // the route just added is hidden by the filter, so there is nothing to point at
	pointer                 bool            // the table points at the route just added while the form waits for the next
	activity                []Entry         // the messages, oldest first, kept between runs
	activitySeen            int             // how many of them were showing when the Activity tab was last in view
	tabFlash                int             // frames of the unread mark's blink left
	askFlash                int             // frames of the input area\'s pencil blink left
	panelTab                panelTab        // the tab the panel shows
	cmpA, cmpB              cmpPick         // the two routes marked for comparison (c)
	panelTop                int             // the first line of its body shown
	confirmContext          string          // the status line when a question was asked, shown above it
	autosaveOff             bool            // A turned autosave off: saving is up to you
	lastCarrier             string          // the carrier of the last route added, or else of the latest saved
	history                 History         // the carriers, vendors and places used before, for suggesting
	savedCarriers           []string        // the carriers in the saved sets, for suggesting
	savedVendors            []string        // the vendors in the saved sets, for suggesting
	changeFlash             int             // frames left of the pencil blinking in the dots before the value of changeField (change.go)
	changeField             int
	savedPlaces             []string                                // and the origins and destinations
	clipboard               []Route                                 // routes copied or cut, for pasting here or into another set
	herePlace               string                                  // where you are now (the Here field), kept in .here.json, never saved with a set
	hereSetAt               time.Time                               // when it was set
	hereAsked               map[string]bool                         // measurements from Here started (or done, or failed), by hereKey
	hereBusy                int                                     // measurements from Here still out; the home lookups wait until it is 0
	hereOK, hereFailed      int                                     // the finished ones since the last summary
	hereLimited             int                                     // measurements the map service refused for going too fast, this session
	vendorUsualFailed       bool                                    // a refresh of the vendors' usual counts failed: not tried again until picr restarts
	hereRefreshing          bool                                    // a read of the phone to refresh an old Here is out
	hereRecalc              map[string]bool                         // routes that had a measurement when Here last changed: measured again whatever their verdict
	hereLowered, hereRaised int                                     // verdicts the drives from Here changed since the last summary
	hereHoldUntil           time.Time                               // a rate limit asked picr to wait until then before measuring more
	hereSource              string                                  // "phone" when Here came from the phone
	phoneRead               func(context.Context) (PhoneFix, error) // reads the phone's location over USB; nil in tests
	markHere                bool                                    // a new Here was entered: Update looks up how exactly it is located
	homeMark, hereMark      string                                  // the icons for how exactly Home and Here were located, once looked up (here.go)
	hereMarkFor             string                                  // the Here that hereMark is for
	prefilled               [numFields]bool
	routes                  []Route
	sort                    SortKey
	filter                  Filter
	settings                Settings
	norm                    normView          // what the typical-values row shows (mean, range or off)
	width                   int               // the terminal width, once known
	alertsAll               bool              // the panel is made taller (v)
	routeMode               routeMode         // the Route column layout (a prototype)
	now                     func() time.Time  // the clock; tests replace it
	costInputs              []textinput.Model // mpg, gas $/gal, IRS $/mile, wear $/mile, home state
	costFocus               int
	inTable                 bool // the cursor is in the periodic table (below the cost fields), on row tableSel of the table as drawn
	tableSel                int
	mode                    mode
	inputs                  []textinput.Model
	focus                   int
	sel                     int // selected row in ranked order
	editing                 int // index into routes of the route being edited, or -1
	err                     error
	status                  string

	store         Store
	setName       string // saved set currently open, or ""
	savedKey      string // routesKey of the routes as last saved or opened
	openFailed    string // why the last set to open could not be read, for an empty table to say instead of "No routes yet"; "" once a set opens
	nameInput     textinput.Model
	paletteInput  textinput.Model
	closeInput    textinput.Model
	closeRoute    int     // the route (index into routes) being closed
	bidRoute      int     // the route a bid time is being asked for
	bidWhich      bidKind // and which flag it is: the offer, the acceptance or the denial
	bidClear      bool    // asking whether to clear a flag that is set, rather than for its time
	paletteSel    int
	viewAll       bool // every saved set is shown together, read-only
	travelBusy    int  // travel lookups in flight
	travelWaiting int  // retries of lookups that timed out or were refused, not yet sent again
	travelTries   map[string]int
	batch         travelBatch // what the lookups since the last summary found
	noCtrlP       bool        // Ctrl+P is left alone (VS Code keeps it when picr is run with go run there)
	paletteReturn mode        // mode to go back to when the palette closes
	filterInput   textinput.Model
	searchInput   textinput.Model
	openDir       string // the folder the Open dialog is showing, "" for the sets directory
	openEntries   []openEntry
	openSel       int
	openMarked    map[string]bool // sets marked for opening together, by path
	viewLabel     string          // what the all-sets view is showing, for the set line
	confirmPrompt string
	confirmAction func(*model) tea.Cmd
	helpReturn    mode // mode to go back to when help closes
	helpTop       int  // the first help line shown, when the help is taller than the terminal
	height        int  // the terminal height, once known

	checked    map[string]time.Time // periodic items you marked checked, by ID (.periodic.json)
	taxChecks  map[string]TaxCheck  // what the last look at each tax source found (.taxcheck.json)
	vcache     *verdictCache        // the verdicts and the verdict order, kept until what they depend on changes (verdictcache.go)
	frame      *frameMemo           // the ranking and alerts the screen being drawn uses, only while View runs (framememo.go)
	vview      *viewCache           // that memo, kept for the next screen until what it depends on changes (framememo.go)
	analysis   analysisView         // the analysis screen's state
	vehView    vehiclesView         // the Vehicles screen
	dev        bool                 // development data is in use (devmode.go): the header says so
	vehicles   []Vehicle            // every vehicle, one active (vehicle.go); the active one is also in settings.Vehicle
	allOffers  []Route              // every saved offer, read when the Analysis tab was chosen (paylimits.go: savedOffers)
	payRead    string               // what was typed in Pay when it was read as cents ("2995"); "" when it was not
	payReadAs  string               // what the Pay field then held ("29.95"): the note goes when it is changed
	specs      Specs                // the model and EPA mpg lookups of the Vehicles screen; nil turns it off
	epaCache   map[string]epaResult // the EPA mpg and fuel found, by epaKey
	modelCache map[string][]string  // the models NHTSA listed for a make and a year, kept for the session (vehiclelookup.go)
	pages      Pages                // fetches the tax source pages; nil turns the tax checks off
	periodicOn bool                 // warn on the main screen about due periodic items (set by main; tests leave it off)
	gas        GasPrices            // looks up the weekly gas price; nil turns that off
	travel     Travel               // looks up road miles to an origin; nil turns that off
	homeKey    string               // the home city and ZIP last looked up on the costs screen
	homeRes    Resolution           // what they looked up as
	homeReport bool                 // report the home lookup on the status line when it lands
	homeBusy   bool                 // the lookup is still out
	asked      map[string]bool      // travel lookups sent (in flight, done or failed), by where from and origin
	warmed     map[string]bool      // lookups started early for the route being typed, same keys; only the geo cache keeps their answer
}

func routesKey(routes []Route) string {
	// What is saved of every route, hashed (savedHash): a quarter of the time printing them all took, which the set line's
	// unsaved mark did on every screen. What is not saved (the drives measured from Here) is not in it: a measurement
	// landing is not a change to the set, so it never makes quitting ask about unsaved changes.
	return fmt.Sprintf("%d:%x", len(routes), savedHash(routes))
}

// dirty reports whether the routes differ from what was last saved or opened.
func (m model) dirty() bool { return routesKey(m.routes) != m.savedKey }

func newModel(store Store) model {
	m := model{vcache: &verdictCache{}, vview: &viewCache{}, panelTab: DefaultTab, store: store, sort: DefaultSort, now: time.Now, editing: -1, savedKey: routesKey(nil), inputs: make([]textinput.Model, numFields), asked: map[string]bool{}, travelTries: map[string]int{}}
	m.nameInput = textinput.New()
	m.nameInput.Prompt = "Name: "
	m.nameInput.CharLimit = 60
	m.nameInput.Width = 30
	m.costInputs = newCostInputs()
	var err error
	if m.settings, err = store.LoadSettings(); err != nil {
		m.status = "using default costs: " + err.Error()
	}
	if m.vehicles, err = store.LoadVehicles(); err != nil {
		m.status = "using the default vehicle: " + err.Error()
	}
	m.settings.UseVehicle(ActiveVehicle(m.vehicles))
	if m.checked, err = store.LoadPeriodic(); err != nil {
		m.status = "ignoring the periodic dates: " + err.Error()
	}
	m.allOffers, _ = savedOffers(store) // every saved offer, for the Analysis tab and its indicator
	if m.taxChecks, err = store.LoadTaxChecks(); err != nil {
		m.status = "ignoring the tax checks: " + err.Error()
	}
	m.activity = store.LoadActivity()
	m.activitySeen = len(m.activity)
	m.paletteInput = newPaletteInput()
	m.closeInput = textinput.New()
	m.closeInput.Prompt = "Closed at: "
	m.closeInput.CharLimit = 30
	m.closeInput.Width = 30
	m.filterInput = textinput.New()
	m.filterInput.Prompt = "Posted in the last: "
	m.filterInput.Placeholder = "1h:30m, 1 30, 90m, 90 (blank clears)"
	m.filterInput.CharLimit = 20
	m.filterInput.Width = 36
	m.searchInput = textinput.New()
	m.searchInput.Prompt = "Search: "
	m.searchInput.Placeholder = "vendor, number, from:city, to:city (blank clears)"
	m.searchInput.CharLimit = 80
	m.searchInput.Width = 52
	for i := range m.inputs {
		t := textinput.New()
		t.Placeholder = fieldHints[i]
		t.CharLimit = 40
		t.Width = 40
		m.inputs[i] = t
	}
	m.inputs[fNotes].CharLimit, m.inputs[fNotes].Width = 300, 70
	m.inputs[fHere].SetValue(m.herePlace)
	m.setPrompts()
	for _, f := range []int{fCarrier, fVendor, fOrigin, fDestination, fFit} {
		m.inputs[f].ShowSuggestions = true
	}
	m.focus = fVendor // a new route starts on Vendor
	m.inputs[fVendor].Focus()
	m.loadSuggestions()
	return m
}

// The costs screen's inputs, in order: 0-3 the cost numbers (mpg, gas, IRS rate, wear), 4-7 the home
// fields (state, city, ZIP, address), 8-11 the tax fields (federal %, state %, county %, target $/hr), then the
// masked secrets from firstSecretField on.
const (
	firstHomeField   = 4
	firstTaxField    = 8
	firstSecretField = 12
)

func newCostInputs() []textinput.Model {
	labels := []string{"Vehicle mpg", "Gas $/gal", "IRS $/mile", "Wear $/mile", "Home state", "Home city", "Home ZIP", "Home address",
		"Fed tax %", "State tax %", "County tax %", "Target $/hr"}
	in := make([]textinput.Model, len(labels))
	for i, l := range labels {
		t := textinput.New()
		t.Prompt = fmt.Sprintf("%-13s", l) // room for the longest, "Home address", and a space
		t.CharLimit = 10
		t.Width = 8
		if l == "Home city" {
			t.CharLimit, t.Width = 40, 22 // "Glen Burnie, MD"
			t.Placeholder = "city, state"
		}
		if l == "Home address" {
			t.CharLimit, t.Width = MaxHomeAddress, 40
			t.Placeholder = "street address"
		}
		if l == "Home ZIP" {
			t.CharLimit, t.Width = 5, 5
			t.Placeholder = "optional"
		}
		if l == "Home state" {
			t.CharLimit = 20 // "District of Columbia"
			t.Width = 14
		}
		in[i] = t
	}
	for _, sec := range Secrets { // a masked field for each secret, after the others
		t := textinput.New()
		t.Prompt = fmt.Sprintf("%-13s", sec.Label)
		t.EchoMode, t.EchoCharacter = textinput.EchoPassword, '•'
		t.CharLimit, t.Width = 200, 22
		in = append(in, t)
	}
	return in
}

func (m model) Init() tea.Cmd {
	return tea.Batch(textinput.Blink, m.autoGas(), m.autoTax(), m.autoPayLimits(), m.autoVendorUsual(), m.markCmds(), m.phoneCmd(true), dayTick())
}

func (m *model) setFocus(i int) tea.Cmd {
	// Saving the first field is when a new route is taken to have been posted.
	if m.focus == fPay && i != fPay && m.editing < 0 && strings.TrimSpace(m.inputs[fPosted].Value()) == "" {
		m.inputs[fPosted].SetValue(whenInput(m.now()))
	}
	if i%numFields != m.focus {
		leaving := m.focus
		m.normalizeField(leaving) // leaving a field: show what it was read as
		if leaving == fVendor {
			m.canonVendorField()
			m.defaultOriginFromVendor()
		}
		if isBidFlag(leaving) {
			m.linkFlags(leaving)
		}
	}
	m.inputs[m.focus].Blur()
	m.focus = (i + numFields) % numFields
	m.inputs[m.focus].CursorStart() // a field is entered at its start: what is in it is what typing replaces
	if !isFlag(m.focus) && m.inputs[m.focus].Value() != "" {
		m.prefilled[m.focus] = true // the first character typed clears it (and a suggestion starts from it); an arrow or Backspace edits it instead
	}
	return m.inputs[m.focus].Focus()
}

// isExtraField says field i is one of the four about where you are (Home, Here, From here, To here): they are not part
// of the route, and are drawn in the third column, or on lines of their own under the columns (homeLine, hereLine).
func isExtraField(i int) bool { return i == fHome || i == fHere || i == fFromHere || i == fToHere }

// fOriginInfo stands in a column for the line under Origin that says where its travel was measured to; it is not a field.
const fOriginInfo = -1

// fVehicleInfo likewise stands in the second column for the line under Max dim that names the active vehicle (vehicleinfo.go).
const fVehicleInfo = -2

// CountedMark follows the leg (From home, To home or From here) that the miles scope adds to the route's own
// miles, so the form shows which distance net pay is using.
const CountedMark = "⊕"

// hereColWidth is the room for a third column of the form: Here, From here and To here under each other. With
// less width than the two columns and this, they are drawn on a line of their own instead.
const hereColWidth = 52

// hereColumn says the terminal is wide enough for the Here fields to be a third column.
func (m model) hereColumn() bool { return m.width >= 2*formCellWidth+hereColWidth }

// legCounted says leg field f (fFromHome, fToHome or fFromHere) is the drive the miles scope adds to route r.
func (m model) legCounted(f int, r Route) bool {
	switch m.settings.Scope() {
	case MilesFrom:
		return f == fFromHome
	case MilesTo:
		return f == fToHome
	case MilesHere:
		return f == fFromHere
	case MilesLonger:
		_, _, leg := m.settings.Leg(r)
		return f == fFromHome && leg == "travel" || f == fToHome && leg == "drive home"
	}
	return false
}

// countedSuffix is " ⊕" after a leg's value when that leg is the one in use, else "".
func (m model) countedSuffix(ins []textinput.Model, f int) string {
	if ins[f].Value() == "" {
		return ""
	}
	if r, ok := m.shownRoute(); ok && m.legCounted(f, r) {
		return " " + infoStyle.Render(CountedMark)
	}
	return ""
}

// hereCell is one of the four extra fields as a cell of the form: Home (read-only, with an icon for how exactly it was
// located), Here (with that icon and when it was set), or one of the two read-only legs from Here (with what the drive
// was measured to, the counted mark, and a yellow flag when it is stale or could not be measured).
func (m model) hereCell(ins []textinput.Model, f, width int) string {
	in := ins[f]
	// show cuts the value to what is left of width after the prompt (13), an icon and the rest, ending in an ellipsis, so
	// that the icon is never the part that is cut off.
	show := func(rest int) string {
		v := runewidth.Truncate(in.Value(), max(width-13-rest, 4), "…")
		in.Width = runewidth.StringWidth(v)
		in.SetValue(v)
		return v
	}
	switch f {
	case fHome:
		if in.Value() != "" {
			show(0)
			return in.View()
		}
		return in.View()
	case fHere:
		cell := in.View()
		if in.Value() != "" && !(m.mode == modeForm && m.focus == fHere) {
			show(14) // "  set 11/18 9:40am"
			cell = in.View()
			if !m.hereSetAt.IsZero() {
				cell += dimStyle.Render("  set " + FormatWhen(m.hereSetAt, m.now()))
			}
		}
		return cell
	}
	if v := in.Value(); v != "" { // cut to what it shows, so the mark and the flag follow it closely and nothing is cut off
		in.Width = runewidth.StringWidth(v)
	} else {
		in.Width = 13 + runewidth.StringWidth(in.Placeholder) // the width counts the prompt for a placeholder
	}
	cell := in.View() + m.countedSuffix(ins, f)
	if r, ok := m.shownRoute(); ok && in.Value() != "" {
		switch m.hereState(r) {
		case HereStale:
			cell += warnStyle.Render("  stale")
		case HereFailed:
			cell += warnStyle.Render("  failed")
		}
	}
	return cell
}

// fitCell cuts a cell to width cells, with an ellipsis, and pads it.
func fitCell(cell string, width int) string {
	cell = ansi.Truncate(cell, width-1, "…")
	return cell + strings.Repeat(" ", max(0, width-lipgloss.Width(cell)))
}

// homeLine, hereLine and legsLine draw Home, then Here, then From here and To here on lines of their own, for a
// terminal too narrow for the third column.
func (m model) homeLine(ins []textinput.Model) string {
	return strings.TrimRight(fitCell(m.hereCell(ins, fHome, formCellWidth), formCellWidth), " ")
}

func (m model) hereLine(ins []textinput.Model) string {
	return strings.TrimRight(fitCell(m.hereCell(ins, fHere, formCellWidth), formCellWidth), " ")
}

func (m model) legsLine(ins []textinput.Model) string {
	return strings.TrimRight(fitCell(m.hereCell(ins, fFromHere, formCellWidth), formCellWidth)+fitCell(m.hereCell(ins, fToHere, formCellWidth), formCellWidth), " ")
}

// keepRow runs a change that can reorder the table (the sort, the basis, the miles) and keeps the highlight on the
// route that was highlighted, wherever the change moves it. order is the ranking before the change.
func (m *model) keepRow(order []int, change func()) {
	cur := -1
	if m.sel >= 0 && m.sel < len(order) {
		cur = order[m.sel]
	}
	change()
	if cur < 0 || !m.follow(cur) {
		m.sel = 0
	}
}

// sortArrowColour is the colour of the arrow that marks the sorted column's heading. The heading band is drawn in reverse video,
// so the arrow's Background is the colour it shows in and the band behind it is the opposite of the terminal's: light on a
// dark terminal, dark on a light one. So it is a dark amber when the terminal is dark and a bright gold when it is light.
var sortArrowColour = lipgloss.AdaptiveColor{Light: "220", Dark: "130"}

// sortNameStyle draws the name of the sort in the title ("ranked by Net pay") when it is not the default: bold, in an amber that
// reads on either background (the plain gold of checkStyle is too pale on white).
var sortNameStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "130", Dark: "220"})

// isReadOnly says field i only shows a value (the legs measured from home and from Here, and Home itself), so the
// cursor skips it.
func isReadOnly(i int) bool {
	return i == fFromHome || i == fToHome || i == fHome || i == fFromHere || i == fToHere
}

// stepField is the field after (dir 1) or before (dir -1) field i in the Tab order, skipping the read-only ones.
func (m model) stepField(i, dir int) int {
	order := formOrder(m.hereColumn())
	pos := 0
	for p, f := range order {
		if f == i {
			pos = p
		}
	}
	for n := 0; n < len(order); n++ {
		pos = (pos + dir + len(order)) % len(order)
		if !isReadOnly(order[pos]) {
			return order[pos]
		}
	}
	return i
}

// formOrder is the fields in the order the form draws them down its columns, which is the Tab order. With room for the third
// column (wide) Posted and Closed are the top of it, after Max dim; without, they follow Fit in the first column.
func formOrder(wide bool) []int {
	var order []int
	for i := 0; i < numFields; i++ {
		if !wide && i == fPosted || !wide && i == fClosed {
			continue
		}
		order = append(order, i)
		if !wide && i == fFitConfirmed {
			order = append(order, fPosted, fClosed)
		}
	}
	return order
}

func (m *model) clearForm() {
	for i := range m.inputs {
		m.inputs[i].Reset()
	}
	m.inputs[fHere].SetValue(m.herePlace) // where you are does not go with the route
	m.editing = -1
	m.prefilled = [numFields]bool{}
	m.prefill()
	m.originSuggest = m.lastOrigin // the same vendor as the last route: its origin is suggested, not filled in
	m.focusVendor()
}

// focusVendor puts the cursor at the start of Vendor, where a new route starts. It does not leave the
// field it was on the way setFocus does, so nothing is filled in (Posted, say) on the way.
func (m *model) focusVendor() tea.Cmd {
	m.inputs[m.focus].Blur()
	m.focus = fVendor
	m.inputs[fVendor].CursorStart()
	if m.inputs[fVendor].Value() != "" {
		m.prefilled[fVendor] = true // the first character typed replaces it
	}
	return m.inputs[fVendor].Focus()
}

// prefill starts the carrier and vendor with those of the last route added. The origin is only suggested
// (originSuggest), so it is not saved unless Tab takes it.
func (m *model) prefill() {
	for field, v := range map[int]string{fCarrier: m.lastCarrier, fVendor: m.lastVendor} {
		if v != "" {
			m.inputs[field].SetValue(v)
			m.prefilled[field] = true
		}
	}
}

// parseForm builds a Route from the inputs, reporting the first bad field.
func (m model) parseForm() (Route, error) {
	v := func(i int) string { return strings.TrimSpace(m.inputs[i].Value()) }
	var r Route
	var err error
	if r.Pay, _, err = ParsePay(v(fPay)); err != nil {
		return r, err
	}
	if m.editing >= 0 && m.editing < len(m.routes) { // a pay already saved as dollars is never read again as cents
		if d, derr := ParseMoney(v(fPay)); derr == nil && d == m.routes[m.editing].Pay {
			r.Pay = d
		}
	}
	if r.Miles, err = ParseNumber(v(fMiles), "miles"); err != nil {
		return r, err
	}
	if r.Miles <= 0 {
		return r, errors.New("miles must be more than zero")
	}
	if r.Duration, err = ParseRouteDuration(v(fDuration)); err != nil {
		return r, err
	}
	n, err := strconv.Atoi(v(fDeliveries))
	if err != nil || n < 1 {
		return r, errors.New("deliveries must be a whole number, 1 or more")
	}
	r.Deliveries = n
	if v(fPosted) != "" {
		if r.PostedAt, err = ParseWhen(v(fPosted), m.now()); err != nil {
			return r, fmt.Errorf("posted: %w", err)
		}
	}
	if v(fClosed) != "" {
		base := r.PostedAt
		if base.IsZero() {
			base = m.now()
		}
		if r.ClosedAt, err = ParseWhen(v(fClosed), base); err != nil {
			return r, fmt.Errorf("closed: %w", err)
		}
		if !r.PostedAt.IsZero() && r.ClosedAt.Before(r.PostedAt.Truncate(time.Minute)) {
			return r, fmt.Errorf("closed: %s is before the route was posted (%s)", FormatWhen(r.ClosedAt, r.PostedAt), FormatWhen(r.PostedAt, r.ClosedAt))
		}
	}
	if r.Fit, err = ParseFit(v(fFit)); err != nil {
		return r, err
	}
	if r.Fit == FitUnknown {
		return r, errors.New("fit is required: easy, tight, no or unsure (u)")
	}
	if r.MultiPickup, err = ParseBool(v(fPickups), "multi-pickup"); err != nil {
		return r, err
	}
	r.Carrier, r.Vendor = v(fCarrier), v(fVendor)
	r.Notes = v(fNotes)
	if r.FitConfirmedAt, err = bidTime(v(fFitConfirmed), bidBase(r.PostedAt, m.now())); err != nil {
		return r, fmt.Errorf("confirmed time: %w", err)
	}
	r.FitVehicle = m.settings.Vehicle.FitKey() // a Fit typed now is for this vehicle; one left as it was keeps its own
	if m.editing >= 0 && m.editing < len(m.routes) {
		// The form shows the Fit for the active vehicle (loadForm), so only a Fit changed from that is a new judgement; one left as
		// it was keeps what was saved (the typed Fit, its confirmation and the vehicle it was for).
		old := m.routes[m.editing]
		if eff := old.ForVehicle(m.settings.Vehicle); eff.Fit == r.Fit && eff.FitConfirmedAt.Truncate(time.Minute).Equal(r.FitConfirmedAt.Truncate(time.Minute)) {
			r.Fit, r.FitConfirmedAt, r.FitVehicle = old.Fit, old.FitConfirmedAt, old.FitVehicle
		}
	}
	bidDay := bidBase(r.PostedAt, m.now())
	if r.BidOfferedAt, err = bidTime(v(fBidOffered), bidDay); err != nil {
		return r, fmt.Errorf("offer time: %w", err)
	}
	if r.BidAcceptedAt, err = bidTime(v(fBidAccepted), bidDay); err != nil {
		return r, fmt.Errorf("accept time: %w", err)
	}
	if r.BidDeniedAt, err = bidTime(v(fBidDenied), bidDay); err != nil {
		return r, fmt.Errorf("deny time: %w", err)
	}
	switch {
	case !r.Offered() && (r.Accepted() || r.Denied()):
		// An answered bid was offered, at the latest then.
		r.BidOfferedAt = r.BidAcceptedAt
		if r.Denied() && !r.Accepted() {
			r.BidOfferedAt = r.BidDeniedAt
		}
	case !r.Offered():
		r.BidAcceptedAt, r.BidDeniedAt = time.Time{}, time.Time{}
	}
	if err := bidProblem(r); err != nil {
		return r, err
	}
	r.Origin, r.Destination = WithHomeState(v(fOrigin), m.settings.HomeState), WithHomeState(v(fDestination), m.settings.HomeState)
	if v(fItems) != "" {
		n, err := strconv.Atoi(v(fItems))
		if err != nil || n < 1 {
			return r, errors.New("items must be a whole number, 1 or more")
		}
		r.Items = n
	}
	for _, f := range []struct {
		field int
		what  string
		dst   *float64
		parse func(s, what string, u UnitSystem) (float64, error)
	}{
		{fHeaviest, "heaviest", &r.HeaviestLb, ParseWeight}, {fTotalLb, "total weight", &r.TotalLb, ParseWeight},
		{fMaxDim, "max dimension", &r.MaxDimIn, ParseLength}, // in the Units setting's unit, or with a suffix (1500mm, 400kg)
	} {
		if v(f.field) == "" {
			continue
		}
		if *f.dst, err = f.parse(v(f.field), f.what, m.settings.Units); err != nil {
			return r, err
		}
	}
	if r.TravelMiles, r.TravelDuration, err = ParseLeg(v(fFromHome), "from home"); err != nil {
		return r, err
	}
	if r.HomeMiles, r.HomeDuration, err = ParseLeg(v(fToHome), "to home"); err != nil {
		return r, err
	}
	if CannotFit(m.settings.Vehicle, r) { // the longest item or the total is over the vehicle's: the Fit is No, and saved as such for this vehicle
		r.Fit, r.FitConfirmedAt, r.FitVehicle = FitNo, time.Time{}, m.settings.Vehicle.FitKey()
	}
	return r, nil
}

func (m *model) loadForm(r Route) {
	set := func(i int, s string) { m.inputs[i].SetValue(s) }
	m.originSuggest = ""
	m.prefilled = [numFields]bool{}
	trim := func(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
	set(fPay, trim(r.Pay))
	set(fMiles, trim(r.Miles))
	set(fDuration, FormatDuration(r.Duration))
	set(fDeliveries, strconv.Itoa(r.Deliveries))
	set(fPosted, whenInput(r.PostedAt))
	set(fClosed, whenInput(r.ClosedAt))
	eff := r.ForVehicle(m.settings.Vehicle) // the Fit as it stands for the active vehicle: a No for a load over its limits, ? for another vehicle's
	set(fFit, eff.Fit.String())
	set(fFitConfirmed, flagText(eff.FitConfirmedAt, r.PostedAt))
	set(fPickups, map[bool]string{true: "y", false: ""}[r.MultiPickup])
	set(fOrigin, r.Origin)
	set(fDestination, r.Destination)
	set(fCarrier, r.Carrier)
	set(fVendor, r.Vendor)
	set(fNotes, r.Notes)
	set(fBidOffered, flagText(r.BidOfferedAt, r.PostedAt)) // the time it was set, blank for a flag that is not
	set(fBidAccepted, flagText(r.BidAcceptedAt, r.PostedAt))
	set(fBidDenied, flagText(r.BidDeniedAt, r.PostedAt))
	// The optional ones are blank when not given.
	opt := func(field int, f float64) {
		set(field, "")
		if f > 0 {
			set(field, trim(f))
		}
	}
	set(fItems, "")
	if r.Items > 0 {
		set(fItems, strconv.Itoa(r.Items))
	}
	if m.settings.Units == UnitsMetric { // the form shows what the Units setting says: kg and cm
		opt(fHeaviest, math.Round(r.HeaviestLb*kgPerLb*10)/10)
		opt(fTotalLb, math.Round(r.TotalLb*kgPerLb*10)/10)
		opt(fMaxDim, math.Round(r.MaxDimIn*cmPerInch))
	} else {
		opt(fHeaviest, r.HeaviestLb)
		opt(fTotalLb, r.TotalLb)
		opt(fMaxDim, r.MaxDimIn)
	}
	set(fFromHome, FormatLeg(r.TravelMiles, r.TravelDuration))
	set(fToHome, FormatLeg(r.HomeMiles, r.HomeDuration))
	set(fHome, m.settings.Home().String()) // not the route's either: where you live
	set(fHere, m.herePlace)                // and where you are
	set(fFromHere, hereLegText(r, true))
	set(fToHere, hereLegText(r, false))
}

func (m *model) submit() {
	if m.viewAll {
		m.err = errors.New("read-only while several sets are shown: o opens one to edit")
		return
	}
	r, err := m.parseForm()
	if err != nil {
		m.err = err
		return
	}
	m.err = nil
	if typed := r.Vendor; typed != "" { // the spelling in use, whatever case it was typed in
		if r.Vendor = m.history.CanonVendor(typed); r.Vendor != typed {
			m.inputs[fVendor].SetValue(r.Vendor)
			defer func() { // after "added" or "updated", which sets the status last
				done := m.status
				m.noteChange(fVendor, "Vendor spelled as", typed, r.Vendor, true)
				m.status = done + "  " + m.status
			}()
		}
	}
	if m.editing >= 0 {
		old := m.routes[m.editing]
		lookedUp := old.TravelFrom != "" && sameLeg(r.TravelMiles, r.TravelDuration, old.TravelMiles, old.TravelDuration)
		switch {
		case lookedUp && r.Origin == old.Origin && r.Vendor == old.Vendor:
			r.TravelMiles, r.TravelDuration = old.TravelMiles, old.TravelDuration
			r.TravelFrom, r.TravelTo, r.TravelAddress, r.VendorPick = old.TravelFrom, old.TravelTo, old.TravelAddress, old.VendorPick // still the looked-up number
		case lookedUp:
			r.TravelMiles, r.TravelDuration = 0, 0 // the old origin's or vendor's number; look it up again
		}
		switch {
		case r.PostedAt.IsZero() || r.PostedAt.Equal(old.PostedAt.Truncate(time.Minute)):
			r.PostedAt = old.PostedAt // blank or unchanged: keep it, seconds and all
		}
		r.Reopened = old.Reopened
		switch {
		case r.ClosedAt.IsZero():
			r.Reopened = r.Reopened || old.Closed() // cleared: open again, and the day ending won't close it
		case r.ClosedAt.Equal(old.ClosedAt.Truncate(time.Minute)):
			r.ClosedAt = old.ClosedAt // unchanged: keep the seconds (23:59:59)
		}
		r.Entry, r.ID = old.Entry, old.ID
		homeLooked := old.HomeFrom != "" && sameLeg(r.HomeMiles, r.HomeDuration, old.HomeMiles, old.HomeDuration)
		switch {
		case homeLooked && r.Destination == old.Destination: // still the destination the drive home was measured from
			r.HomeMiles, r.HomeDuration, r.HomeFrom = old.HomeMiles, old.HomeDuration, old.HomeFrom
		case homeLooked:
			r.HomeMiles, r.HomeDuration = 0, 0 // the old destination's number; look it up again
		}
		r = Revised(old, r, m.now())
		m.routes[m.editing] = r
		m.entered, m.enteredAt = r, m.editing+1
		m.history.Record(r, &old, m.now())
		m.status = "updated"
	} else {
		if r.PostedAt.IsZero() {
			r.PostedAt = m.now()
		}
		r.Entry = nextEntry(m.routes)
		m.routes = append(m.routes, r)
		m.lastVendor = r.Vendor
		if r.Origin != "" {
			m.lastOrigin = r.Origin // a route saved without one does not forget the last
		}
		if r.Carrier != "" {
			m.lastCarrier = r.Carrier
		}
		m.entered, m.enteredAt = r, len(m.routes)
		m.history.Record(r, nil, m.now())
		m.status = "added"
	}
	if m.editing >= 0 {
		m.syncGig(m.editing)
	} else {
		m.syncGig(len(m.routes) - 1)
	}
	m.autoClose() // a route posted on an earlier day closes at once
	m.store.SaveHistory(m.history)
	m.rankHistory()
	idx := len(m.routes) - 1
	if m.editing >= 0 {
		idx = m.editing
	}
	m.clearForm()
	m.suggestFields()
	m.pointer = m.follow(idx)  // the table points at this route; the form is ready for the next
	m.hiddenAdded = !m.pointer // unless a filter hides it
	m.noteAdded(idx)
}

// Update handles msg and keeps the activity log: whatever the app has just said goes in it, and an
// error too unless it is about the form (which is feedback on typing, not activity).
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	before, beforeErr := m.status, m.err
	next, cmd := m.step(msg)
	nm, ok := next.(model)
	if !ok {
		return next, cmd
	}
	_, isKey := msg.(tea.KeyMsg)
	if nm.status != "" && (isKey || nm.status != before) { // a key clears the status first, so what is left is new
		nm.logActivity(nm.status, false)
	}
	if nm.err != nil && nm.err != beforeErr && nm.mode != modeForm {
		nm.logActivity(nm.err.Error(), true)
	}
	nm.clearStaleAdded()
	if nm.markHere { // a new Here: how exactly it is located is looked up (the geo cache keeps it)
		nm.markHere = false
		if ex, ok := nm.travel.(Explainer); ok && strings.TrimSpace(nm.herePlace) != "" {
			place := nm.herePlace
			pl := nm.herePlaceOf(place)
			cmd = tea.Batch(cmd, func() tea.Msg {
				return markMsg{key: place, res: ex.Explain(context.Background(), pl)}
			})
		}
	}
	if c := nm.startHereMeasurements(); c != nil { // Here is set: every available route is measured from it
		cmd = tea.Batch(cmd, c)
	}
	if nm.panelTab == tabAlerts && (nm.sel != m.sel || nm.mode != m.mode || len(nm.routes) != len(m.routes)) {
		nm.panelTop = 0
		nm.followAlerts() // the alerts about the highlighted row come into view
	}
	if nm.activeTab() == tabActivity {
		nm.activitySeen = len(nm.activity)
	}
	if !m.wantsInput() && nm.wantsInput() {
		nm.startAskFlash() // the input area has just opened: the pencil blinks to say it is waiting
	}
	if flash := nm.flashCmd(); flash != nil {
		cmd = tea.Batch(cmd, flash)
	}
	return nm, cmd
}

// step handles msg, then starts any travel lookups the change made necessary.
func (m model) step(msg tea.Msg) (tea.Model, tea.Cmd) {
	if vm, ok := msg.(verifyMsg); ok {
		works := m.applyVerify(vm)
		if m.keyChecking > 0 {
			m.keyChecking--
			m.keyLine, m.keyFailed = m.status, m.keyFailed || !works
			if m.keyChecking == 0 && !m.keyFailed && m.mode == modeCosts {
				m.enterCommandMode() // confirmed: on to the routes, where the message is in the activity log
			}
		}
		return m, nil
	}
	if gm, ok := msg.(gasMsg); ok {
		m.applyGas(gm)
		return m, nil
	}
	if mm, ok := msg.(markMsg); ok {
		m.applyMark(mm)
		return m, nil
	}
	if hm, ok := msg.(hereMsg); ok {
		retry := m.applyHere(hm)
		return m, tea.Batch(retry, m.estimateTravel(), m.estimateHomeLegs()) // the home lookups were waiting for these
	}
	if pm, ok := msg.(phoneMsg); ok {
		m.applyPhone(pm)
		return m, nil
	}
	if pm, ok := msg.(payLimitsMsg); ok {
		m.applyPayLimits(pm)
		return m, nil
	}
	if vm, ok := msg.(vendorUsualMsg); ok {
		m.applyVendorUsual(vm)
		return m, nil
	}
	if em, ok := msg.(epaMsg); ok {
		m.applyEPA(em)
		return m, nil
	}
	if vm, ok := msg.(modelsMsg); ok {
		m.applyModels(vm)
		return m, nil
	}
	if tm, ok := msg.(taxMsg); ok {
		m.applyTax(tm)
		return m, nil
	}
	if hm, ok := msg.(homeMsg); ok {
		if hm.key == homeLookupKey(m.settings.Home()) {
			m.homeMark = resolutionMark(hm.res)
		}
		if hm.key == m.homeKey {
			m.homeRes, m.homeBusy = hm.res, false
			for _, c := range hm.res.Candidates {
				var rl *RateLimitedError
				if errors.As(c.Err, &rl) {
					m.homeKey = "" // tab out of the field again to retry
					if m.savePending {
						m.savePending = false
						m.err = errors.New("the map service asked picr to wait: press Enter again in a minute")
					}
				}
			}
			m.reportHome()
			if m.mode == modeCosts && m.savePending && !m.homeBusy && m.homeKey != "" {
				m.savePending = false
				return m.updateCosts(tea.KeyMsg{Type: tea.KeyEnter}) // the lookup it was waiting for has landed
			}
		}
		return m, nil
	}
	if _, ok := msg.(dayTickMsg); ok {
		if n := m.autoClose(); n > 0 {
			m.status = fmt.Sprintf("The day ended: %d %s auto-closed", n, plural(n, "route", "routes"))
		}
		// once a minute: a phone's Here that has gone old is read again, and the vendors' usual counts when a week old
		return m, tea.Batch(dayTick(), m.refreshHereCmd(), m.autoVendorUsual())
	}
	if tm, ok := msg.(travelMsg); ok {
		retry := m.applyTravel(tm)
		more := m.estimateTravel()
		m.finishTravel()
		return m, tea.Batch(retry, more)
	}
	if _, ok := msg.(retryMsg); ok {
		m.travelWaiting = max(m.travelWaiting-1, 0)
		more := m.estimateTravel()
		m.finishTravel()
		return m, more
	}
	if hm, ok := msg.(homeLegMsg); ok {
		retry := m.applyHomeLeg(hm)
		return m, tea.Batch(retry, m.estimateHomeLegs())
	}
	if _, ok := msg.(homeRetryMsg); ok {
		return m, m.estimateHomeLegs()
	}
	if _, ok := msg.(flashMsg); ok {
		cmd := m.stepFlash() // before m is returned: Go does not say whether "return m, m.stepFlash()" copies m first
		return m, cmd
	}
	next, cmd := m.update(msg)
	if nm, ok := next.(model); ok {
		more := tea.Batch(nm.estimateTravel(), nm.warmTravel(), nm.estimateHomeLegs())
		return nm, tea.Batch(cmd, more, nm.lookupHome(), nm.flashCmd())
	}
	return next, cmd
}

func (m model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if ws, ok := msg.(tea.WindowSizeMsg); ok {
		m.width, m.height = ws.Width, ws.Height
		return m, nil
	}
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m.updateInput(msg)
	}
	m.status = ""
	if key.String() == "ctrl+c" {
		return m, tea.Quit
	}
	if key.String() == "ctrl+p" && !m.noCtrlP && (m.mode == modeForm || m.mode == modeCommand) {
		return m, m.beginPalette()
	}
	switch m.mode {
	case modePalette:
		return m.updatePalette(key)
	case modeClose:
		return m.updateClose(key)
	case modeBid:
		return m.updateBid(key)
	case modeHelp:
		if top, scrolled := m.scrollHelp(key.String()); scrolled {
			m.helpTop = top
			return m, nil
		}
		m.mode = m.helpReturn
		return m, nil
	case modeConfirm:
		return m.updateConfirm(key)
	case modeSave:
		return m.updateSave(key)
	case modeFilter:
		return m.updateFilter(key)
	case modeSearch:
		return m.updateSearch(key)
	case modeCosts:
		return m.updateCosts(key)
	case modeOpen:
		return m.updateOpen(key)
	case modeCompare:
		return m.updateCompare(key)
	case modeAnalysis:
		return m.updateAnalysis(key)
	case modeVehicles:
		return m.updateVehicles(key)
	case modeCommand:
		return m.updateCommand(key)
	}
	return m.updateForm(key)
}

func (m model) updateInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.mode != modeForm {
		return m, nil
	}
	var cmd tea.Cmd
	m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
	return m, cmd
}

// helpLines are the help text's lines; helpRoom is how many fit under the title
// (3 lines) and above the scrolling hint (1), or 0 when the height isn't known.
func (m model) helpLines() []string {
	return strings.Split(strings.TrimRight(helpText(m.store.Dir), "\n"), "\n")
}

func (m model) helpRoom() int {
	if m.height <= 0 {
		return 0
	}
	return max(m.height-4, 1)
}

// scrollHelp is the first line shown after a key, and whether the key scrolled
// (any other key closes the help).
func (m model) scrollHelp(k string) (top int, scrolled bool) {
	room := m.helpRoom()
	maxTop := max(len(m.helpLines())-room, 0)
	if room == 0 || maxTop == 0 {
		return 0, false
	}
	switch k {
	case "up", "k":
		top = m.helpTop - 1
	case "down", "j":
		top = m.helpTop + 1
	case "pgup", "b":
		top = m.helpTop - room
	case "pgdown", " ", "f":
		top = m.helpTop + room
	case "home", "g":
		top = 0
	case "end", "G":
		top = maxTop
	default:
		return 0, false
	}
	return min(max(top, 0), maxTop), true
}

// helpView is the help text, scrolled when it is taller than the terminal so
// nothing runs off the top into the scrollback.
func (m model) helpView() string {
	lines, room := m.helpLines(), m.helpRoom()
	if room == 0 || len(lines) <= room {
		return strings.Join(lines, "\n") + "\n"
	}
	top := min(max(m.helpTop, 0), len(lines)-room)
	hint := fmt.Sprintf("lines %d-%d of %d: ↑ ↓ PgUp PgDn Home End scroll, any other key goes back", top+1, top+room, len(lines))
	return strings.Join(lines[top:top+room], "\n") + "\n" + dimStyle.Render(hint) + "\n"
}

func (m *model) showHelp() {
	m.helpReturn, m.helpTop = m.mode, 0
	m.mode = modeHelp
}

func (m model) updateForm(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc":
		if m.editing >= 0 {
			m.clearForm()
			m.err = nil
			return m, nil
		}
		m.enterCommandMode()
		return m, nil
	case "f1":
		m.showHelp()
		return m, nil
	case "?":
		// A ? in an empty field is help; elsewhere it's text.
		if m.inputs[m.focus].Value() == "" {
			m.showHelp()
			return m, nil
		}
	case "tab", "down":
		if key.String() == "tab" && m.acceptSuggestion() {
			return m, nil
		}
		return m, m.setFocus(m.stepField(m.focus, 1))
	case "shift+tab", "up":
		return m, m.setFocus(m.stepField(m.focus, -1))
	case "ctrl+x":
		m.closeNowAndSave()
		return m, nil
	case "ctrl+g": // measure the route being edited from Here (h in the table); Ctrl+H is Backspace on many terminals
		if m.editing < 0 {
			m.status = info("Add the route first: then h in the table, or Ctrl+G while editing it, measures it from Here")
			return m, nil
		}
		m.normalizeField(m.focus) // a Here just typed counts, as on leaving the field
		return m.measureHereRow(m.editing)
	case "enter":
		// The required fields come first; past them Enter adds the route.
		if m.focus < fFit || m.focus == fHere { // Here is not part of the route: Enter keeps it and moves on
			return m, m.setFocus(m.stepField(m.focus, 1))
		}
		snap := m.snapshotRoutes()
		if m.submit(); m.err == nil {
			m.autosave(snap)
		}
		return m, nil
	}
	if isFlag(m.focus) { // a flag holds its time: typing edits it, blank clears it, and Space on an empty one sets it to now
		if m.formClosed() && isBidFlag(m.focus) {
			m.err = errors.New("a closed route takes no bid: clear Closed first")
			return m, nil
		}
		if key.String() == " " && !flagOn(m.inputs[m.focus].Value()) {
			m.setFormFlag(m.focus)
			return m, nil
		}
		return m.updateInput(key)
	}
	if m.prefilled[m.focus] { // typing replaces what the field was started with; any other key keeps it to edit
		if key.Type == tea.KeyRunes {
			m.inputs[m.focus].SetValue("")
		}
		m.prefilled[m.focus] = false
	}
	return m.updateInput(key)
}

// formInputs are the fields as drawn. In command mode they show the
// highlighted route, so the form that adds and edits a route also reads out its
// details as the highlight moves; the inputs themselves are left alone.
func (m model) formInputs() []textinput.Model {
	if m.mode != modeCommand {
		return m.inputs
	}
	order := m.ranked()
	if m.sel < 0 || m.sel >= len(order) {
		return m.inputs
	}
	shown := m
	shown.inputs = append([]textinput.Model(nil), m.inputs...)
	shown.loadForm(m.routes[order[m.sel]])
	return shown.inputs
}

// The form is in two columns of seven fields: the fields run down the first,
// then down the second, which is the order Tab steps through them. Each column
// is formCellWidth wide, with room for a field's hint.
var formColumns = []int{9, 9}

const formCellWidth = 52

// vendorCellWidth is the room for the Carrier line before its flags (at most flagsCellWidth cells and a space follow it).
const flagsCellWidth = 21                                                   // ⚑⚑ accept Nov 3 15:45
const vendorCellWidth = formCellWidth - flagsCellWidth - 2 - adviceColWidth // the verdict icon and its space come between the carrier and the flags

// originAccuracy is the icon after the Origin label: how exactly the travel's end was located. A vendor's shop is
// found at a street address (📍), a ZIP typed in the origin is its centre (📮), else the city's centre (🚕); "" until
// the travel has been looked up.
func (m model) originAccuracy() string {
	r, ok := m.shownRoute()
	if !ok {
		return ""
	}
	switch r.TravelMark() {
	case VendorMark:
		return AddressMark
	case ZipMark:
		return ZipMark
	case CityMark:
		return CityMark
	}
	return ""
}

// travelInfo is what the form says under the Origin value about the route it shows, indented under it: the vendor's
// shop's street address, "ZIP 21032" or "city centre". The icon for how exactly it was located is by the label, and
// the shop has no icon of its own: 🛍️ is one cell wide where some terminals draw it and two where lipgloss counts it,
// which shifted the next column left. The city and state are left off; the route already names them.
func (m model) travelInfo() string {
	r, ok := m.shownRoute()
	if !ok {
		return ""
	}
	mark := r.TravelMark()
	switch {
	case mark == "":
		return ""
	case r.TravelTo == TravelToVendor:
		if r.TravelAddress == "" {
			return dimStyle.Render("the shop")
		}
		return dimStyle.Render(r.TravelAddress)
	case mark == ZipMark:
		return dimStyle.Render("ZIP " + zipIn(r.Origin))
	}
	return dimStyle.Render("city centre")
}

// shownRoute is the route the form is showing: the highlighted one in command mode, or the one being edited.
func (m model) shownRoute() (Route, bool) {
	switch {
	case m.mode == modeCommand:
		order := m.ranked()
		if m.sel < 0 || m.sel >= len(order) {
			return Route{}, false
		}
		return m.routes[order[m.sel]], true
	case m.editing >= 0 && m.editing < len(m.routes):
		return m.routes[m.editing], true
	}
	return Route{}, false
}

// NeedsHomeHint is shown in the travel fields, in place of their hint, while no Home is saved: travel to the
// origin and the drive home are measured from and to it, so nothing is calculated without it.
const NeedsHomeHint = "Home config required"

// needsHome is true for a travel field that cannot be calculated yet for want of a Home: Home itself, From home and To home.
func (m model) needsHome(field int) bool {
	if !m.settings.Home().Empty() {
		return false
	}
	return field == fToHome || field == fHome || field == fFromHome
}

// fitCellWidth is the room for the Fit line before its confirmation.
const fitCellWidth = 24

// fitFlagView draws the fit's confirmation to go after the Fit value, for any fit: a dim flag until it is
// confirmed, then a green flag with the time. While it has the keys it shows its time to edit (Space sets now).
func (m model) fitFlagView(ins []textinput.Model) string {
	on := flagOn(ins[fFitConfirmed].Value())
	focused := m.mode == modeForm && m.focus == fFitConfirmed
	style := dimStyle
	if on {
		style = acceptedStyle
	}
	if focused {
		style = style.Reverse(true)
	}
	out := " " + style.Render(BidFlag)
	if focused {
		shown := ins[fFitConfirmed]
		shown.Prompt, shown.Placeholder, shown.Width = "", "Space: now", 11
		return out + " " + acceptedStyle.Render("confirmed") + " " + shown.View()
	}
	if on {
		out += " " + acceptedStyle.Render(strings.TrimSpace("confirmed "+strings.TrimSpace(ins[fFitConfirmed].Value())))
	}
	return out
}

// formView lays the fields out in columns side by side.
func (m model) formView() string { return m.formViewAt(0) }

// formViewAt is the form at a level of room: 0 has everything; 1 drops the Home, Here and From/To here lines that sit under
// the columns on a narrow screen (a wide one has them in a third column, which costs no row); 2 drops the Vehicle line and
// the Notes line too, which is the least a very short terminal can do (the title line then names the vehicle and flags notes).
func (m model) formViewAt(level int) string {
	ins := append([]textinput.Model(nil), m.formInputs()...)
	for i := range ins {
		// The width counts the prompt for a placeholder but not for a value, so allow for both.
		ins[i].Width = 13 + 1 + 20
		ins[i].Placeholder = strings.TrimSuffix(ins[i].Placeholder, " (optional)")
		if i == fPosted {
			ins[i].Placeholder = postedHint()
		}
		if m.settings.Units == UnitsMetric { // the same equivalents, with the bare number in the unit it is read in
			switch i {
			case fHeaviest:
				ins[i].Placeholder = "20, 20kg, 45lb"
			case fTotalLb:
				ins[i].Placeholder = "140, 140kg, 310lb"
			case fMaxDim:
				ins[i].Placeholder = "132, 132cm, 52in"
			}
		}
		if (i == fOrigin || i == fDestination) && m.settings.HomeState != "" {
			ins[i].Placeholder = "city, ST (else " + m.settings.HomeState + ")"
		}
		// The input draws both its hint and the rest of a suggestion with PlaceholderStyle: the hint only
		// shows in an empty field, the completion only after something is typed, so the field's state picks.
		ins[i].TextStyle, ins[i].PlaceholderStyle, ins[i].CompletionStyle = valueStyle, hintStyle, suggestStyle
		if ins[i].Value() != "" {
			ins[i].PlaceholderStyle = suggestStyle
		}
		// The character under a cursor that is not showing is a value too, and a field that does not have the
		// keys offers nothing: the input keeps the completion from the last key typed in it, which would show
		// after a value that was loaded since (the table's highlighted route) as a stray tail.
		ins[i].Cursor.TextStyle = valueStyle
		if m.mode != modeForm || i != m.focus {
			ins[i].SetSuggestions(nil)
		}
		if g := m.ghostFor(i); g != "" { // the expected value, gray, with the cursor on its first character: Tab takes it
			ins[i].Placeholder = g
			ins[i].PlaceholderStyle = suggestStyle // a suggestion, not a hint
		}
		if m.needsHome(i) {
			ins[i].Placeholder = NeedsHomeHint
		}
		if mark := m.changeMark(i); mark != "" { // flashing: the pencil in the leader dots, one cell before the value
			ins[i].Prompt = promptMarkBeforeValue(i, mark, m.settings.Units)
		}
		switch i { // how exactly the place is located, just after the label, in the room the leader dots leave
		case fOrigin:
			ins[i].Prompt = promptWithMark(i, m.originAccuracy(), m.settings.Units)
		case fHome:
			ins[i].Prompt = promptWithMark(i, m.homeAccuracy(), m.settings.Units)
		case fHere:
			ins[i].Prompt = promptWithMark(i, m.hereAccuracy(), m.settings.Units)
		case fMaxDim, fTotalLb: // whether the typed size or weight fits the active vehicle
			ins[i].Prompt = promptWithMark(i, m.fitIcon(i, ins[i].Value()), m.settings.Units)
		}
		if isReadOnly(i) { // read-only: dim
			ins[i].TextStyle, ins[i].Cursor.TextStyle = dimStyle, dimStyle
		}
		if i == fFromHere || i == fToHere { // and what is missing said in the empty field
			r, _ := m.shownRoute()
			switch m.hereState(r) {
			case HereUnset:
				ins[i].Placeholder = "set Here, or H"
			case HereNotCalculated:
				ins[i].Placeholder = "measuring, or h"
			case HereFailed:
				ins[i].Placeholder = "could not be measured"
			}
		}
	}
	// The fields drawn as lines: all but the flags, which are drawn after the Carrier value.
	var lines []int
	for _, i := range formOrder(m.hereColumn()) {
		if !isFlag(i) && i != fNotes && !isExtraField(i) {
			lines = append(lines, i)
		}
	}
	// Room after the Carrier value for the flags: its width counts the prompt for a placeholder but not for a value.
	ins[fCarrier].Width = 13 + 1 + 24
	if v := ins[fCarrier].Value(); v != "" { // as wide as the value, so what is cut is a long name and not blank padding (which showed an ellipsis)
		ins[fCarrier].Width = min(runewidth.StringWidth(v), vendorCellWidth-13-1)
	}
	// The columns: the fields run down the first, then the second. With room (hereColumn) the second stops after Max dim
	// and a third holds the home fields, then the Here ones; without it, From home and To home end the second and Home
	// and the Here fields are lines of their own under the columns (homeLine and hereLine, dropped with Notes).
	var cols [][]int
	if m.hereColumn() {
		cols = [][]int{lines[:7], append(append([]int(nil), lines[7:len(lines)-4]...), fVehicleInfo), {fPosted, fClosed, fHome, fFromHome, fToHome, fHere, fFromHere, fToHere}}
	} else {
		cols = [][]int{lines[:formColumns[0]], lines[formColumns[0]:]}
	}
	if m.travelInfo() != "" { // the Origin's address goes on a line under it, indented under its value
		for ci, col := range cols {
			for i, f := range col {
				if f == fOrigin {
					cols[ci] = append(append(append([]int(nil), col[:i+1]...), fOriginInfo), col[i+1:]...)
					break
				}
			}
		}
	}
	rows := 0
	for _, c := range cols {
		rows = max(rows, len(c))
	}
	var b strings.Builder
	for r := 0; r < rows; r++ {
		line := ""
		for ci, col := range cols {
			cell := ""
			if r < len(col) && col[r] == fOriginInfo {
				cell = strings.Repeat(" ", 13) + m.travelInfo()
			} else if r < len(col) && col[r] == fVehicleInfo {
				cell = m.vehicleCell()
			} else if r < len(col) {
				field := col[r]
				if isExtraField(field) {
					cell = m.hereCell(ins, field, hereColWidth)
				} else {
					cell = ins[field].View()
				}
				if field == fCarrier { // cut to a fixed width so the flags line up, then the flags
					cell = ansi.Truncate(cell, vendorCellWidth, "…")
					v, ok := m.formVerdict() // the verdict icon of the route the form shows, just before the bid flags
					cell += strings.Repeat(" ", max(0, vendorCellWidth-lipgloss.Width(cell))) + " " + adviceIconCell(v, ok, func(st lipgloss.Style, s string) string { return st.Render(s) }) + m.flagsView(ins)
				}
				if field == fFit { // cut to a fixed width so the confirmation lines up, then it
					cell = ansi.Truncate(cell, fitCellWidth, "…")
					cell += strings.Repeat(" ", max(0, fitCellWidth-lipgloss.Width(cell))) + m.fitFlagView(ins)
				}
				if changed := m.changeNote(ins, field); changed != "" { // pay, miles or time that moved: arrow, Δ and size
					shown := ins[field]
					shown.Width = runewidth.StringWidth(shown.Value())
					cell = shown.View() + " " + changed // the input leaves a cell for its cursor, so one space more makes two
				}
				if width, ok := m.cueFor(field, ins[field]); ok {
					// The cue follows the suggestion closely, in the hint's colour: the field is cut to the
					// width of what is typed (or, for Origin's suggestion, the prompt and the suggestion; the
					// prompt counts for a placeholder) so nothing pads between them.
					shown := ins[field]
					shown.Width = width
					cell = shown.View() + "   " + hintStyle.Render(TabCue)
				}
				if suffix := m.countedSuffix(ins, field); suffix != "" && (field == fFromHome || field == fToHome) {
					shown := ins[field]
					shown.Width = runewidth.StringWidth(shown.Value())
					cell = shown.View() + suffix
				}
			}
			switch {
			case ci == 2: // the third column: cut to its width
				line += fitCell(cell, hereColWidth)
			default:
				if ci < len(cols)-1 { // a long value or a suggestion's tail must not push the next column along
					cell = ansi.Truncate(cell, formCellWidth-1, "…")
				}
				line += cell + strings.Repeat(" ", max(0, formCellWidth-lipgloss.Width(cell)))
			}
		}
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	if level >= 2 {
		return b.String()
	}
	if !m.hereColumn() { // on lines of their own: the Here ones go first on a short screen, then the vehicle and Notes
		b.WriteString(strings.TrimRight(fitCell(m.vehicleCell(), formCellWidth), " ") + "\n")
		if level == 0 {
			b.WriteString(m.homeLine(ins) + "\n")
			b.WriteString(m.hereLine(ins) + "\n")
			b.WriteString(m.legsLine(ins) + "\n")
		}
	}
	// Notes: a line of its own, as wide as the two columns.
	notes := ins[fNotes]
	notes.Width = formCellWidth*2 - 13 - 2
	if notes.Value() != "" {
		notes.Width -= 14
	}
	b.WriteString(strings.TrimRight(notes.View(), " ") + "\n")
	return b.String()
}

func (m *model) enterCommandMode() {
	m.pointer, m.hiddenAdded = false, false
	m.mode = modeCommand
	if shown := len(m.ranked()); m.sel >= shown { // a row to show, never a blank
		m.sel = max(shown-1, 0)
	}
	m.inputs[m.focus].Blur()
	m.nameInput.Blur()
	m.filterInput.Blur()
	m.searchInput.Blur()
	m.closeInput.Blur()
}

func (m *model) enterFormMode() tea.Cmd {
	if m.viewAll {
		return nil // the form is only a read-out of the highlighted route while all the sets are shown
	}
	m.pointer = false
	m.mode = modeForm
	m.inputs[m.focus].CursorStart()
	return m.inputs[m.focus].Focus()
}

func (m *model) askConfirm(prompt string, action func(*model) tea.Cmd) {
	m.mode = modeConfirm
	m.confirmContext = strings.TrimSpace(m.status) // what was just said, shown with the question so neither is lost
	m.confirmPrompt = prompt
	m.confirmAction = action
	m.inputs[m.focus].Blur()
	m.nameInput.Blur()
	m.filterInput.Blur()
	m.searchInput.Blur()
	m.closeInput.Blur()
}

func (m model) updateConfirm(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	action := m.confirmAction
	m.confirmAction = nil
	var cmd tea.Cmd
	if key.String() == "y" && action != nil {
		cmd = action(&m)
	} else {
		m.status = "Cancelled"
	}
	if m.mode == modeConfirm {
		m.enterCommandMode()
	}
	return m, cmd
}

func (m model) updateSearch(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc":
		m.enterCommandMode()
		return m, nil
	case "enter":
		m.filter.Search, m.sel = strings.TrimSpace(m.searchInput.Value()), 0
		if m.filter.Search == "" {
			m.status = "Search cleared"
		} else {
			m.status = fmt.Sprintf("Search %q: %d routes (/ to change or clear)", m.filter.Search, len(m.ranked()))
		}
		m.enterCommandMode()
		return m, nil
	}
	var cmd tea.Cmd
	m.searchInput, cmd = m.searchInput.Update(key)
	return m, cmd
}

func (m model) updateFilter(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc":
		m.err = nil
		m.enterCommandMode()
		return m, nil
	case "enter":
		f := m.filter // keeps the duplicates-only switch
		f.PostedWithin = 0
		if strings.TrimSpace(m.filterInput.Value()) != "" {
			d, err := ParseRouteDuration(m.filterInput.Value())
			if err != nil {
				m.err = err
				return m, nil
			}
			f.PostedWithin = d
		}
		m.err = nil
		m.filter, m.sel = f, 0
		m.status = "Filter: " + f.String()
		m.enterCommandMode()
		return m, nil
	}
	var cmd tea.Cmd
	m.filterInput, cmd = m.filterInput.Update(key)
	return m, cmd
}

func (m *model) beginCosts() {
	m.mode = modeCosts
	m.err = nil
	m.keyChecking, m.keyFailed, m.keyLine = 0, false, ""
	m.fillCosts(m.settings)
	m.costFocus, m.inTable, m.tableSel = 0, false, 0
}

func (m *model) fillCosts(s Settings) {
	for i, v := range []float64{s.MPG, s.GasPerGal, s.IRSPerMile, s.WearPerMile} {
		m.costInputs[i].SetValue(strconv.FormatFloat(v, 'f', -1, 64))
		m.costInputs[i].CursorEnd()
	}
	for i, v := range []string{s.HomeState, s.HomeCity, s.HomeZip, s.HomeAddress} {
		m.costInputs[firstHomeField+i].SetValue(v)
		m.costInputs[firstHomeField+i].CursorEnd()
	}
	for i, v := range []float64{s.FedRate * 100, s.StateRate * 100, s.CountyRate * 100, s.NetHrTarget} {
		m.costInputs[firstTaxField+i].SetValue(strconv.FormatFloat(math.Round(v*1e4)/1e4, 'f', -1, 64))
		m.costInputs[firstTaxField+i].CursorEnd()
	}
	for i := firstSecretField; i < len(m.costInputs); i++ {
		m.costInputs[i].SetValue("") // a saved secret is never shown; blank keeps it
		m.costInputs[i].Placeholder = m.secretPlaceholder(Secrets[i-firstSecretField])
	}
}

func (m *model) focusCost(i int) tea.Cmd {
	m.costInputs[m.costFocus].Blur()
	m.costFocus = (i + len(m.costInputs)) % len(m.costInputs)
	return m.costInputs[m.costFocus].Focus()
}

func (m model) updateCosts(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.costsAsk {
		return m.updateCostsAsk(key)
	}
	m.savePending = false // a key of your own stops the waiting
	switch key.String() {
	case "esc":
		m.err = nil
		m.keyChecking = 0 // leaving: the result still lands on the status line and in the activity log
		m.costInputs[m.costFocus].Blur()
		m.enterCommandMode()
		return m, nil
	case "ctrl+r":
		m.fillCosts(DefaultSettings())
		return m, nil
	case "ctrl+g": // update the shown periodic item now, or say where to check
		cmd, msg := m.runPeriodicRows(m.shownItems())
		m.status = info(msg)
		return m, cmd
	case "ctrl+t": // mark the shown periodic items checked today
		if msg := m.markCheckedRows(m.shownItems()); msg != "" {
			m.status = info(msg)
		}
		return m, nil
	case "tab", "down":
		return m, m.stepCosts(1)
	case "shift+tab", "up":
		return m, m.stepCosts(-1)
	case "enter":
		if !m.inTable && m.costFocus < len(m.costInputs)-1 {
			return m, m.focusCost(m.costFocus + 1)
		}
		if proceed, cmd := m.homeGate(); !proceed {
			return m, cmd // waiting for the home lookup, or asking about it, on this screen
		}
		next := m.settings
		var err error
		for i, dst := range []*float64{&next.MPG, &next.GasPerGal, &next.IRSPerMile, &next.WearPerMile} {
			if *dst, err = ParseNumber(m.costInputs[i].Value(), strings.ToLower(strings.TrimSpace(m.costInputs[i].Prompt))); err != nil {
				m.err = err
				return m, nil
			}
		}
		next.HomeState = ""
		if v := strings.TrimSpace(m.costInputs[4].Value()); v != "" {
			code, ok := NormalizeState(v)
			if !ok {
				m.err = errors.New("home state must be a US state like MD or Maryland")
				return m, nil
			}
			next.HomeState = code
		}
		next.HomeCity = strings.TrimSpace(m.costInputs[5].Value())
		stateFilled := false
		if next.HomeState == "" && next.HomeCity != "" { // the city says it: no need to type the state twice
			if _, st := splitState(next.HomeCity); st != "" {
				next.HomeState, stateFilled = st, true
			}
		}
		if next.HomeCity != "" {
			next.HomeCity = WithHomeState(next.HomeCity, next.HomeState)
		}
		next.HomeZip = strings.TrimSpace(m.costInputs[6].Value())
		next.HomeAddress = strings.TrimSpace(m.costInputs[7].Value())
		for i, dst := range []*float64{&next.FedRate, &next.StateRate, &next.CountyRate} {
			pct, err := ParseNumber(m.costInputs[firstTaxField+i].Value(), strings.ToLower(strings.TrimSpace(m.costInputs[firstTaxField+i].Prompt)))
			if err != nil {
				m.err = err
				return m, nil
			}
			*dst = math.Round(pct/100*1e6) / 1e6
		}
		next.NetHrTarget = 0 // blank: no target
		if v := strings.TrimSpace(m.costInputs[firstTaxField+3].Value()); v != "" {
			if next.NetHrTarget, err = ParseNumber(v, "target $/hr"); err != nil {
				m.err = err
				return m, nil
			}
		}
		if err := next.Validate(); err != nil {
			m.err = err
			return m, nil
		}
		if next.GasPerGal != m.settings.GasPerGal {
			// Typed by hand: the weekly refresh keeps off it, unless it is the EIA's price again.
			next.GasManual = next.GasRef == 0 || next.GasPerGal != next.GasRef
		}
		secretsSaved, err := m.saveSecretFields()
		if err != nil {
			m.err = err
			return m, nil
		}
		markSetByHand(&m.settings, &next, m.now())
		next.UpdatedAt = m.now()
		list := append([]Vehicle(nil), m.vehicles...) // the mpg and wear on this screen are the active vehicle's: kept with it
		for i := range list {
			if list[i].Active {
				list[i].MPG, list[i].MPGSetAt, list[i].WearPerMile, list[i].WearSetAt = next.MPG, next.MPGSetAt, next.WearPerMile, next.WearSetAt
			}
		}
		if err := m.setVehicles(list); err != nil {
			m.err = fmt.Errorf("couldn't save the vehicle's mpg and wear: %w", err)
			return m, nil
		}
		next.Vehicle = m.settings.Vehicle
		if err := m.store.SaveSettings(next); err != nil {
			m.err = fmt.Errorf("couldn't save costs: %w", err)
			return m, nil
		}
		homeChanged := next.Home() != m.settings.Home()
		m.settings, m.err = next, nil
		if homeChanged {
			m.homeMark = "" // until the lookup for the new home lands, the icon is for what it is
		}
		m.costInputs[m.costFocus].Blur()
		m.status = "Costs persisted"
		for _, c := range secretsSaved {
			m.status += "  " + info(c.message())
		}
		if stateFilled {
			m.status += "  " + info("Home state set to "+next.HomeState+" from the city")
		}
		keyCmd := m.verifySecrets(secretsSaved)
		for i := firstSecretField; i < len(m.costInputs); i++ { // a saved key is never shown: blank keeps it
			m.costInputs[i].SetValue("")
			m.costInputs[i].Placeholder = m.secretPlaceholder(Secrets[i-firstSecretField])
		}
		if m.keyChecking = countVerifiable(secretsSaved); m.keyChecking > 0 {
			m.keyFailed, m.keyLine = false, "" // stay here until the key is confirmed (see applyVerify)
		} else {
			m.enterCommandMode()
		}
		if !homeChanged {
			return m, keyCmd // the home, and so everything looked up from it, is as it was
		}
		m.asked = map[string]bool{}
		m.homeReport = !next.Home().Empty()
		cmd := m.startHomeLookup(next.Home())
		m.reportHome() // at once, if this home was already looked up
		return m, tea.Batch(cmd, keyCmd)
	}
	if m.inTable {
		return m, nil // typing goes nowhere in the table
	}
	var cmd tea.Cmd
	m.costInputs[m.costFocus], cmd = m.costInputs[m.costFocus].Update(key)
	return m, cmd
}

// stepCosts moves the cursor one place round the costs screen: down the cost fields, then down the periodic table's
// rows, then back to the first field (and the reverse going up).
func (m *model) stepCosts(dir int) tea.Cmd {
	rows := len(m.periodicRows())
	last := len(m.costInputs) - 1
	switch {
	case m.inTable && dir > 0 && m.tableSel < rows-1:
		m.tableSel++
	case m.inTable && dir > 0: // past the last row: round to the first field
		m.inTable = false
		return m.focusCost(0)
	case m.inTable && m.tableSel > 0:
		m.tableSel--
	case m.inTable: // above the first row: back to the last field
		m.inTable = false
		return m.focusCost(last)
	case dir > 0 && m.costFocus == last: // below the last field: into the table
		m.costInputs[m.costFocus].Blur()
		m.inTable, m.tableSel = true, 0
	case dir < 0 && m.costFocus == 0: // above the first field: round to the table's last row
		m.costInputs[m.costFocus].Blur()
		m.inTable, m.tableSel = true, rows-1
	default:
		return m.focusCost(m.costFocus + dir)
	}
	return nil
}

func (m model) costsView() string {
	var b strings.Builder
	b.WriteString(m.askHeading("Costs") + "\n")
	b.WriteString(dimStyle.Render("Vehicle: "+m.settings.Vehicle.DisplayName()+" (C in the table). The mpg and wear below are shared by all vehicles.") + "\n")
	notes := append(m.costNotes(), m.taxNotes()...) // none for the home fields, which sit between the two
	for i, in := range m.costInputs {
		b.WriteString(in.View())
		if i >= firstTaxField && i < firstSecretField {
			if n := notes[4+i-firstTaxField]; n.text != "" {
				style := dimStyle
				if n.differs {
					style = warnStyle
				}
				b.WriteString(" " + style.Render(n.text))
			}
		} else if i >= 4 && i < firstTaxField || i >= firstSecretField { // the home fields: what each is used for, and what is shared
			pad := 0 // line the notes up
			for _, h := range m.costInputs[4:] {
				pad = max(pad, lipgloss.Width(h.View()))
			}
			note := ""
			if k := i - 4; k < len(homePurposes) {
				note = homePurposes[k]
			} else {
				note = m.secretNote(Secrets[i-firstSecretField])
			}
			b.WriteString(strings.Repeat(" ", pad-lipgloss.Width(in.View())) + " " + dimStyle.Render(note))
			if i >= firstSecretField {
				if hint := m.secretHint(Secrets[i-firstSecretField]); hint != "" {
					b.WriteString("\n" + strings.Repeat(" ", pad) + " " + dimStyle.Render(hint))
				}
			}
		}
		if i < 4 {
			style := dimStyle
			if notes[i].differs {
				style = warnStyle
			}
			b.WriteString(" " + style.Render(notes[i].text))
		}
		b.WriteString("\n")
	}
	b.WriteString(m.homeView())
	b.WriteString(m.homeAskView())
	b.WriteString(m.keyCheckView())
	if m.err != nil {
		b.WriteString("\n" + badStyle.Render(m.err.Error()) + "\n")
	} else {
		b.WriteString("\n")
	}
	if !m.inTable {
		b.WriteString(m.costDetail(m.costFocus))
	}
	b.WriteString("\n" + m.periodicTable())
	b.WriteString(m.periodicDetails(m.shownItems()))
	b.WriteString("\n" + dimStyle.Render(fmt.Sprintf("x switches the basis (now: %s).", m.settings.Basis)) + "\n")
	return b.String()
}

func (m model) updateCommand(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.viewAll {
		switch key.String() {
		case "a", "i", "enter", "e", "d", "u", "w", "W", "X", "P", "V", "b", "B", "z", "F":
			m.status = "Read-only while several sets are shown. o opens one to edit."
			return m, nil
		}
	}
	order := m.ranked()
	switch key.String() {
	case "1", "2", "3", "4": // choose a panel tab; the key of the tab shown goes back to Alerts
		m.chooseTab(key.String())
	case "pgup", "pgdown": // scroll the panel
		n := m.wantedBody()
		if key.String() == "pgup" {
			n = -n
		}
		m.scrollPanel(n, m.wantedBody())
	case "up", "k":
		if m.sel > 0 {
			m.sel--
		}
	case "down", "j":
		if m.sel < len(order)-1 {
			m.sel++
		}
	case "s":
		m.keepRow(order, func() { m.sort = (m.sort + 1) % numSortKeys })
	case "S":
		m.keepRow(order, func() { m.sort = (m.sort + numSortKeys - 1) % numSortKeys })
	case "e":
		if len(order) > 0 {
			m.editing = order[m.sel]
			m.loadForm(m.routes[m.editing])
			m.focus = fPay
			return m, m.enterFormMode()
		}
	case "d":
		if len(order) > 0 {
			i := order[m.sel]
			snap, label := m.snapshotRoutes(), m.actionLabel("delete of", i)
			m.retractGig(m.routes[i])
			m.routes = append(m.routes[:i], m.routes[i+1:]...)
			if m.sel >= len(order)-1 && m.sel > 0 {
				m.sel--
			}
			m.status = "deleted"
			m.appendGigNote()
			m.saveAction(snap, label)
		}
	case "ctrl+a", "alt+a": // autosave off and on; a chord, so it is not hit by accident
		m.autosaveOff = !m.autosaveOff
		m.status = map[bool]string{true: "Autosave off: w saves", false: "Autosave on (once the set has been saved by hand)"}[m.autosaveOff]
	case "V": // the vendor's shop found is the wrong one: look for the next
		if len(order) > 0 {
			return m.nextVendorLocation(order[m.sel])
		}
	case "M": // the highlighted route's notes in full
		m.showNotes(order)
	case "c": // compare: mark A, then c on another route
		m.markCompare(order)
	case "y": // copy
		if len(order) > 0 {
			m.copyRoute(order[m.sel])
		}
	case "X": // cut: copy, then delete
		if len(order) > 0 {
			i := order[m.sel]
			snap, label := m.snapshotRoutes(), m.actionLabel("cut of", i)
			m.copyRoute(i)
			m.retractGig(m.routes[i])
			m.routes = append(m.routes[:i], m.routes[i+1:]...)
			if m.sel >= len(order)-1 && m.sel > 0 {
				m.sel--
			}
			m.status = "Cut: " + m.status
			m.appendGigNote()
			m.saveAction(snap, label)
		}
	case "P": // paste
		snap, n := m.snapshotRoutes(), len(m.clipboard)
		m.paste()
		if n > 0 {
			m.saveAction(snap, fmt.Sprintf("paste of %d %s", n, plural(n, "route", "routes")))
		}
	case "U": // undo the last action that was saved
		m.undoLast()
	case "O":
		return m.showAllSets()
	case "C": // the vehicles
		return m.openVehicles()
	case "A":
		return m.openAnalysis()
	case ":":
		return m, m.beginPalette()
	case "u":
		if len(order) > 0 {
			return m.toggleClosed(order[m.sel])
		}
	case "b": // a bid was offered (lower case)
		if len(order) > 0 {
			return m.bidKey(order[m.sel], bidOffer)
		}
	case "B": // and accepted (upper case)
		if len(order) > 0 {
			return m.bidKey(order[m.sel], bidAccept)
		}
	case "F": // the fit was checked (again to clear)
		if len(order) > 0 {
			return m.confirmFit(order[m.sel])
		}
	case "z": // or denied
		if len(order) > 0 {
			return m.bidKey(order[m.sel], bidDeny)
		}
	case "ctrl+x":
		m.closeNowAndSave()
		return m, nil
	case "N":
		start := func(m *model) tea.Cmd {
			m.leaveViewAll()
			m.lastOrigin, m.lastVendor = "", ""
			m.routes, m.sel = nil, 0
			m.setName, m.savedKey = "", routesKey(nil)
			m.clearUndo()
			m.clearForm()
			m.status = "New session: no set is open, so saving asks for a name"
			return m.enterFormMode() // the cursor is in the form, on Vendor, ready for the first route
		}
		if m.unsaved() {
			m.askConfirm("Discard unsaved routes and start a new session? (y/n)", start)
			return m, nil
		}
		return m, start(&m)
	case "/":
		m.mode = modeSearch
		m.err = nil
		m.searchInput.SetValue(m.filter.Search)
		m.searchInput.CursorEnd()
		return m, m.searchInput.Focus()
	case "f":
		m.mode = modeFilter
		m.err = nil
		m.filterInput.SetValue("")
		if m.filter.PostedWithin > 0 {
			m.filterInput.SetValue(FormatDuration(m.filter.PostedWithin))
		}
		m.filterInput.CursorEnd()
		return m, m.filterInput.Focus()
	case "n":
		m.norm = (m.norm + 1) % numNormViews
		switch m.norm {
		case normMedian:
			m.status = "Typical values: the median of each column (n for the middle half)"
		case normMiddle:
			m.status = "Typical values: the middle half where it fits, else the median (n for the mean)"
		case normMean:
			m.status = "Typical values: the mean of each column (n to hide them)"
		default:
			m.status = "Typical values hidden (n for the median)"
		}
	case "v":
		m.alertsAll = !m.alertsAll
		if m.alertsAll {
			m.status = "Panel made taller to show more (v for the usual size)"
		} else {
			m.status = "Panel back to the usual size (v for taller)"
		}
	case "alt+v": // only the highlighted route's vendor, and again for all vendors
		if m.filter.Vendor != "" {
			m.filter.Vendor, m.sel = "", 0
			m.status = "Showing all vendors"
			break
		}
		order := m.ranked()
		if m.sel < 0 || m.sel >= len(order) || strings.TrimSpace(m.routes[order[m.sel]].Vendor) == "" {
			m.status = "The highlighted route has no vendor to filter by"
			break
		}
		m.filter.Vendor, m.sel = strings.TrimSpace(m.routes[order[m.sel]].Vendor), 0
		m.status = "Showing only " + m.filter.Vendor + " (alt+v for all vendors)"
	case "D":
		m.filter.DuplicatesOnly = !m.filter.DuplicatesOnly
		m.sel = 0
		if m.filter.DuplicatesOnly {
			m.status = "Showing only possible duplicates (D for all routes)"
		} else {
			m.status = "Showing all routes"
		}
	case "g":
		m.beginCosts()
		return m, m.costInputs[m.costFocus].Focus()
	case "r":
		m.routeMode = (m.routeMode + 1) % numRouteModes
		m.status = fmt.Sprintf("Route column: %s  (%d of %d, r for the next)", m.routeMode, m.routeMode+1, numRouteModes)
	case "x":
		scope := m.settings.Scope()
		m.keepRow(order, func() { m.settings.Basis, m.settings.Miles = m.settings.Basis.Next(), scope }) // x leaves the miles scope as it is
		m.status = "Basis: " + m.settings.BasisName() + "  (x next basis, m next miles)"
		if err := m.store.SaveSettings(m.settings); err != nil {
			m.err = err
		}
	case "m":
		m.keepRow(order, func() { m.settings.Miles = m.settings.Scope().Next() })
		n, of := m.settings.Scope().Position()
		m.status = fmt.Sprintf("Miles(%d/%d): %s: %s  (m next)", n, of, m.settings.Scope(), scopeSentence(m.settings))
		if m.settings.Miles == MilesHere {
			if len(order) > 0 {
				if note := m.hereNote(m.routes[order[m.sel]]); note != "" {
					m.status += "  " + info("Here: "+note)
				}
			}
		}
		if err := m.store.SaveSettings(m.settings); err != nil {
			m.err = err
		}
	case "h": // Here: measure this row again, from where you are to its origin and back from its destination
		return m.measureHere(order)
	case "H": // Here: ask the phone, over USB, where it is
		if m.phoneRead == nil {
			m.status = info("The phone's location is not available here")
			return m, nil
		}
		m.status = info("Asking the phone for its location…")
		return m, m.phoneCmd(false)
	case "p":
		if m.gas == nil {
			m.status = info("Gas price lookup is off")
		} else {
			m.status = info("Looking up this week's gas price…")
			return m, fetchGas(m.gas, m.settings.HomeState, false)
		}
	case "l":
		if len(order) > 0 {
			if end := m.routes[order[m.sel]].Destination; end != "" {
				m.setHerePlace(end)
				m.status = info("Here is now " + end + " (L clears it): every route worth measuring is measured from there")
			} else {
				m.err = errors.New("that route has no destination to be at")
			}
		}
	case "L":
		m.setHerePlace("")
		m.status = info("Here is cleared: the miles are the route's own, and no travel is calculated")
	case "w":
		m.saveCurrent()
	case "W":
		m.beginSaveAs()
	case "o":
		m.beginOpen()
	case "a", "i", "enter": // a new route starts on Vendor, wherever the form was left
		if m.viewAll {
			return m, nil
		}
		if m.editing < 0 {
			m.focusVendor()
		}
		return m, m.enterFormMode()
	case "?":
		m.showHelp()
	case "q":
		if m.unsaved() {
			m.askConfirm("Quit and discard unsaved routes? (y/n)", func(*model) tea.Cmd { return tea.Quit })
			return m, nil
		}
		return m, tea.Quit
	}
	return m, nil
}

func money(f float64) string {
	if f < 0 {
		return fmt.Sprintf("-$%.2f", -f)
	}
	return fmt.Sprintf("$%.2f", f)
}

// note is one piece of a route's notes; red pieces stand out in any row.
type note struct {
	text string
	red  bool
}

// notes lists the things that make a route harder than its pay suggests.
func notes(r Route) []note { return notesIn(r, UnitsUS) }

// notesIn is notes with the weights and the size in the Units setting's unit.
func notesIn(r Route, u UnitSystem) []note {
	w := func(lb float64) string { return WeightText(lb, u, true) }
	l := func(in float64) string { return LengthText(in, u, true) }
	var n []note
	if r.Closed() {
		if r.AutoClosed() {
			n = append(n, note{text: "auto-closed"})
		} else {
			n = append(n, note{text: "closed " + FormatWhen(r.ClosedAt, r.PostedAt)})
		}
	}
	switch {
	case r.Accepted():
		n = append(n, note{text: strings.TrimSpace(BidAcceptedMark + " bid accepted " + BidClock(r.BidAcceptedAt))})
	case r.Denied():
		n = append(n, note{text: strings.TrimSpace(BidDeniedMark + " bid denied " + BidClock(r.BidDeniedAt))})
	case r.Offered():
		n = append(n, note{text: strings.TrimSpace(BidOfferedMark + " bid offered " + BidClock(r.BidOfferedAt))})
	}
	if r.FitConfirmed() {
		n = append(n, note{text: strings.TrimSpace(FitConfirmedMark + " fit confirmed " + BidClock(r.FitConfirmedAt))})
	}
	if r.Set != "" {
		n = append(n, note{text: "in " + r.Set})
	}
	if r.MultiPickup {
		n = append(n, note{text: "multi-pickup"})
	}
	if r.Heavy() {
		n = append(n, note{"heavy " + shortUnit(w(r.HeaviestLb)), r.VeryHeavy()})
	} else if r.HeaviestLb > 0 {
		n = append(n, note{text: shortUnit(w(r.HeaviestLb)) + " max"})
	}
	if r.Items > 0 {
		n = append(n, note{text: fmt.Sprintf("%d items", r.Items)})
	}
	if r.TotalLb > 0 {
		n = append(n, note{text: shortUnit(w(r.TotalLb)) + " total"})
	}
	if r.MaxDimIn > 0 {
		n = append(n, note{text: "longest " + shortUnit(l(r.MaxDimIn))})
	}
	if r.TravelMiles > 0 || r.TravelDuration > 0 {
		var t []string
		if r.TravelMiles > 0 {
			est := ""
			if r.TravelFrom != "" {
				est = "~" // looked up, not typed
			}
			t = append(t, fmt.Sprintf("%s%gmi", est, r.TravelMiles))
		}
		if r.TravelDuration > 0 {
			t = append(t, FormatDuration(r.TravelDuration))
		}
		mark := ""
		if tm := r.TravelMark(); tm != "" {
			mark = tm + " " // what it was measured to: the city or the vendor's shop
		}
		n = append(n, note{text: mark + "travel " + strings.Join(t, " ")})
	}
	if h := r.HomeLeg(); h != "" {
		n = append(n, note{text: HomeMark + " home " + h})
	}
	if r.Notes != "" { // your own, last, cut so one long note does not wreck the table; the form has all of it
		n = append(n, note{text: NoteMark + " " + runewidth.Truncate(r.Notes, NoteMaxCells, "…")})
	}
	return n
}

// NoteMark leads a gig's own note in the table's Notes column, and NoteMaxCells is how much of it shows there.
const (
	NoteMark     = "✎"
	NoteMaxCells = 40
)

func flags(r Route) string {
	var parts []string
	for _, n := range notes(r) {
		parts = append(parts, n.text)
	}
	return strings.Join(parts, ", ")
}

// MultiPickupMark is the symbol for a route with several pickups: three right arrows.
const MultiPickupMark = "⇶"

// rankDigits is how many digits the largest rank has.
func rankDigits(rows int) int { return len(strconv.Itoa(max(rows, 1))) }

// rankWidth is the rank column: the digits, a cell for the * tie marker, the two cells of the compare mark and a space, then
// the advice column (its icon and a space) before the Route column.
func rankWidth(rows int) int { return rankDigits(rows) + 1 + 2 + adviceColWidth }

func rankHeader(rows int) string {
	return fmt.Sprintf("%-*s  ", rankDigits(rows)+1, "#") // the advice column's heading follows it (A, or the sort arrow)
}

// alertHeader is the alerts column's heading.
const alertHeader = "⚠"

// style is how a level is drawn: yellow to review, red when it is wrong or over a limit.
func (l AlertLevel) style() lipgloss.Style {
	switch l {
	case LevelBad:
		return badStyle
	case LevelCheck:
		return checkStyle
	case LevelOffered:
		return offeredStyle
	case LevelAccepted:
		return acceptedStyle
	case LevelUnsure:
		return unsureStyle
	case LevelDenied:
		return deniedStyle
	}
	return reviewStyle
}

func padRight(s string, w int) string {
	if n := runewidth.StringWidth(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// routeGap is the number of spaces between the longest route and the next column.
const routeGap = 1

// titleLine is the first line: the name, the active vehicle (the model, so it shows on every layout), the development data
// bar, and with withNoteFlag the mark for notes the form has no room to show (M shows them).
func (m model) titleLine(withNoteFlag bool) string {
	s := titleStyle.Render("picr") + dimStyle.Render("  pick the best route  ·  "+m.settings.Vehicle.DisplayName()) + devBar(m.dev)
	if withNoteFlag && m.notesHidden() {
		s += "  " + dimStyle.Render(NoteMark+" notes: M")
	}
	return s
}

// notesHidden says the route the form shows has notes.
func (m model) notesHidden() bool {
	ins := m.formInputs()
	return len(ins) > fNotes && strings.TrimSpace(ins[fNotes].Value()) != ""
}

func (m model) View() string {
	m.frame = m.viewMemo() // the ranking and alerts, from the last screen when nothing they depend on changed (framememo.go)
	var b strings.Builder
	title := m.titleLine(false)
	b.WriteString(title + "\n")
	b.WriteString(m.setLineView() + "\n")
	if w := m.settings.StaleWarning(m.now()); w != "" && m.mode != modeHelp && m.mode != modeCosts {
		b.WriteString(warnStyle.Render("⚠ "+w) + "\n")
	}
	if v := m.settings.Vehicle; !v.MPGKnown() && m.mode != modeHelp && m.mode != modeCosts && m.mode != modeVehicles {
		b.WriteString(warnStyle.Render(fmt.Sprintf("⚠ %s has no mpg: net pay uses %s mpg, the Prius v's. Set its own on the Vehicles screen (C).", v.DisplayName(), trimNum(DefaultMPG, 0))) + "\n")
	}
	if m.periodicOn && m.mode != modeHelp && m.mode != modeCosts {
		if w := m.periodicWarning(); w != "" {
			b.WriteString(styled(warnStyle, info(w)) + "\n")
		}
	}
	if m.mode == modeHelp || m.mode == modePalette || m.mode == modeOpen || m.mode == modeCosts || m.mode == modeCompare || m.mode == modeAnalysis || m.mode == modeVehicles {
		b.WriteString("\n")
	} else {
		b.WriteString(m.modeHeading() + "\n") // which of the form and the table has the keys
	}
	switch m.mode {
	case modeHelp:
		b.WriteString(m.helpView())
		return b.String()
	case modePalette:
		b.WriteString(m.paletteView())
		return b.String()
	case modeOpen:
		b.WriteString(m.openView())
		return b.String()
	case modeCosts:
		b.WriteString(m.costsView())
		b.WriteString("\n" + m.footer() + "\n")
		return b.String()
	case modeCompare:
		b.WriteString(m.compareView())
		b.WriteString("\n" + m.footer() + "\n")
		return b.String()
	case modeAnalysis:
		b.WriteString(m.analysisScreen())
		b.WriteString("\n" + m.footer() + "\n")
		return b.String()
	case modeVehicles:
		b.WriteString(m.vehiclesScreen())
		b.WriteString("\n" + m.footer() + "\n")
		return b.String()
	}
	head := b.String()
	headShort := m.titleLine(true) + strings.TrimPrefix(head, title) // the short one flags notes the form no longer shows
	prefix, prefixMid, prefixShort := head+m.formViewAt(0), head+m.formViewAt(1), headShort+m.formViewAt(2)
	legend := dimStyle.Render(" ("+RequiredMark+") Pay, Miles, Duration, Deliveries, Fit and Posted are required; Posted fills itself in. The rest are optional") + "\n"
	feedback := m.formFeedback() + "\n" // the line under the form: why a field did not read, or that a route is being edited
	// Above the table, then the table in what room is left (0 for no limit). If the table would get
	// too little, the panel's body shrinks, then the form's legend goes, then the panel's body.
	above := func(level, body int) (string, int) {
		s := prefix + legend + feedback + m.askArea() + "\n"
		if level == 1 { // the form without the Here lines
			s = prefixMid + legend + feedback + m.askArea() + "\n"
		}
		if level >= 2 { // nothing but the form (without its Notes line): no legend or spare blank lines
			s = prefixShort
			if feedback != "\n" {
				s += feedback
			}
			s += m.askArea()
		}
		if m.height <= 0 {
			return s, 0
		}
		return s, m.height - strings.Count(s, "\n") - m.footerHeight() - 2 - (body + 2) // the panel's strip and body, and the last message
	}
	want := m.wantedBody()
	steps := [][2]int{{0, want}, {0, panelBodyLeast}, {1, panelBodyLeast}, {2, panelBodyLeast}, {2, 2}, {2, 1}, {2, 0}}
	if want < panelBodyLeast {
		steps = steps[:0]
		steps = append(steps, [2]int{0, want})
	}
	var top string
	var room, body int
	for _, st := range steps {
		top, room = above(st[0], st[1])
		body = st[1]
		if m.height <= 0 || room >= tableMinLines {
			break
		}
	}
	if m.height > 0 {
		room = max(room, 1)
	}
	table := m
	table.alertsInPanel = true
	return top + table.tableIn(room) + "\n" + m.panelView(body) + m.lastMessage() + "\n" + m.footer() + "\n"
}

// confirmContextLines is what was said just before a question, wrapped to the terminal, to show above it.
func (m model) confirmContextLines() []string {
	if m.mode != modeConfirm || m.confirmContext == "" {
		return nil
	}
	w := m.width
	if w <= 0 {
		w = 100
	}
	return strings.Split(ansi.Wrap(m.confirmContext, w-1, ""), "\n")
}

// formBadge and tableBadge name the two places keys go, so it is never a guess: the form (typing a route)
// or the table (selecting one). Each has its own colour.
var (
	formBadge  = lipgloss.NewStyle().Reverse(true).Bold(true).Foreground(lipgloss.Color("2"))
	tableBadge = lipgloss.NewStyle().Reverse(true).Bold(true).Foreground(lipgloss.Color("6"))
)

// modeHeading is the line above the form: FORM when keys are typed into it, TABLE when they select a route
// (the form then only reads the highlighted one out).
func (m model) modeHeading() string {
	if m.mode == modeForm {
		what := "a new route  ·  Tab/Enter go on, Esc to the table"
		switch {
		case m.editing >= 0:
			what = fmt.Sprintf("editing route %s  ·  Enter saves, Esc cancels", m.routeLabel(m.editing))
		case m.pointer && len(m.routes) > 0:
			what = fmt.Sprintf("the next route  ·  the table points at the one just added (%s)", m.routeLabel(m.routeAtSel()))
		case m.hiddenAdded:
			what = "the next route  ·  the one just added is hidden by the filter (Esc, then / f D alt-v change it)"
		}
		return formBadge.Render(" FORM ") + " " + dimStyle.Render(what)
	}
	what := "no routes yet  ·  a adds one"
	order := m.ranked()
	if len(order) == 0 && len(m.routes) > 0 {
		what = fmt.Sprintf("all %d routes are hidden by the filter  ·  / f D alt-v change it", len(m.routes))
	}
	if len(order) > 0 && m.sel >= 0 && m.sel < len(order) {
		what = fmt.Sprintf("the form shows route %s, row %d of %d  ·  ↑↓ select, e edit, a add a route", m.routeLabel(order[m.sel]), m.sel+1, len(order))
	}
	return tableBadge.Render(" TABLE ") + " " + dimStyle.Render(what)
}

// routeAtSel is the highlighted row's route, an index into the routes (0 when there is none).
func (m model) routeAtSel() int {
	if order := m.ranked(); m.sel >= 0 && m.sel < len(order) {
		return order[m.sel]
	}
	return 0
}

// routeLabel names a route the way the Route column does, with its entry number.
func (m model) routeLabel(i int) string {
	if i < 0 || i >= len(m.routes) {
		return ""
	}
	r := m.routes[i]
	name := routeName(r, i+1, m.routeMode, m.settings.HomeState)
	if r.Entry > 0 {
		return fmt.Sprintf("%s %s%d", name, EntryHeader, r.Entry)
	}
	return name
}

// footerHeight is how many lines the footer takes: two, and the context of a question above them.
func (m model) footerHeight() int {
	if m.asking() {
		return 1 // just the keys that answer the input area
	}
	return footerLines
}

// footerLines is how many lines the footer takes; tableMinLines is the least the
// table should get before the net pay working is hidden to make room (the title,
// description, blank line, typical values, headings and three rows).
const (
	footerLines   = 2
	tableMinLines = 8
)

// footer is two lines: the prompt or hotkeys, then more hotkeys.
// paletteKeys names the keys that open the command palette in command mode.
func (m model) paletteKeys() string {
	if m.noCtrlP {
		return ":"
	}
	return ": or Ctrl+P"
}

func (m model) footer() string {
	two := func(a, b string) string { return dimStyle.Render(a) + "\n" + dimStyle.Render(b) }
	switch m.mode {
	case modeConfirm: // the question is in the input area above the table
		return hintLines("y yes  any other key cancels")
	case modeSave:
		return hintLines("Enter save  Esc cancel")
	case modeClose:
		return hintLines("Enter mark closed  Esc cancel  (a time is on the day it was posted, or add a date: 11/2 " + map[bool]string{true: "15:45", false: "3:45pm"}[Clock24] + ")")
	case modeBid:
		if m.bidClear {
			return hintLines("Enter or y clears it  Esc keeps it")
		}
		return hintLines("Enter set it  Esc cancel  (a time is on the day it was posted, or add a date: 11/2 " + map[bool]string{true: "15:45", false: "3:45pm"}[Clock24] + ")")
	case modeFilter:
		return hintLines("Enter apply  Esc cancel")
	case modeSearch:
		return two("Enter search  Esc cancel  blank clears", "every word or number must match; from:city  to:city  vendor:name  \"quotes for spaces\"")
	case modeCosts:
		if m.costsAsk {
			return two("y keep the address  n remove it and save", "Esc go back to editing")
		}
		if m.inTable {
			return two("Tab/↓ next  Shift+Tab/↑ back  Enter save", "Ctrl+G run  Ctrl+T checked  Esc cancel")
		}
		return two("Tab/↓ next  Shift+Tab/↑ back  Enter next, then save", "Ctrl+G update  Ctrl+T checked  Ctrl+R defaults  Esc cancel")
	case modeVehicles:
		if m.vehView.editing {
			return two("Tab/↓ next  Shift+Tab/↑ back  Enter next, then save  Ctrl+S save now", "a size or weight can end in mm, cm, in, kg or lb  Esc cancel")
		}
		return two("↑↓ select  Enter make active  a add  e edit  d delete  x units", "Esc, q or C back to the table  Ctrl+C quit")
	case modeAnalysis:
		return two("1-8 or ←→ tab  s sort  x basis  m miles  f which offers  r which dates  l route miles/hours", "↑↓ PgUp PgDn scroll  Esc, q or A back to the table  Ctrl+C quit")
	case modeCompare:
		return two("↑↓ B steps through the other routes  x swap A and B", "Esc, c or q back to the table  Ctrl+C quit")
	case modeCommand:
		return two("↑↓ select  e edit  d delete  a add  s/S sort  f filter  "+m.paletteKeys()+" all commands",
			"g costs  x basis  m miles  r route  w/W save (as)  o open  N new  ? help  q quit")
	}
	if m.noCtrlP {
		return two("Tab/↓ next field  Shift+Tab/↑ back  Enter add (once past Deliveries)",
			"Esc commands, then : for the command palette  ? help  Ctrl+C quit")
	}
	return two("Tab/↓ next field  Shift+Tab/↑ back  Enter add (once past Deliveries)",
		"Esc commands  Ctrl+P command palette  ? help  Ctrl+C quit")
}

// setLine says which saved set is open and whether it has unsaved changes.
func (m model) setLine() string {
	return strings.NewReplacer(markStart, "", markEnd, "").Replace(m.setLineMarked())
}

// setLineView is the set line as drawn: dim, with the autosave indicator drawn apart so it can flash.
func (m model) setLineView() string {
	line := m.setLineMarked()
	i, j := strings.Index(line, markStart), strings.Index(line, markEnd)
	if i < 0 || j < i {
		return dimStyle.Render(line)
	}
	return dimStyle.Render(line[:i]) + m.drawMark(line[i+len(markStart):j]) + dimStyle.Render(line[j+len(markEnd):])
}

// setLineMarked is setLine with the indicator between markStart and markEnd.
func (m model) setLineMarked() string {
	name := m.setName
	if m.viewAll {
		name = m.viewLabel + " together, read-only"
	} else if name == "" {
		name = "unsaved routes"
	}
	if m.unsaved() {
		name += " *"
	}
	if mark := m.autoMark(); mark != "" {
		name += markStart + mark + markEnd
	}
	if m.filter.Active() {
		name += "  ·  filter: " + m.filter.String()
	}
	return name
}

// shown says what the table holds: the name of the set, or of what is shown together, the number of
// files (when more than one) and the number of routes, as in "testdata:3 files,21 routes" or "today:4 routes".
func (m model) shown() string {
	name, files := m.setName, 1
	switch {
	case m.viewAll:
		sets := map[string]bool{}
		for _, r := range m.routes {
			sets[r.Set] = true
		}
		name, files = m.viewLabel, len(sets)
	case name == "":
		name, files = "unsaved", 0
	}
	routes := fmt.Sprintf("%d %s", len(m.routes), plural(len(m.routes), "route", "routes"))
	if files > 1 {
		return fmt.Sprintf("%s:%d files,%s", name, files, routes) // the file count is only news when there are several
	}
	return name + ":" + routes
}

// filtersOn lists the filters that are on, each with its value in quotes: search "walm", filter "1h:30m".
func (m model) filtersOn() string {
	var on []string
	if q := strings.TrimSpace(m.filter.Search); q != "" {
		on = append(on, fmt.Sprintf("search %q", q))
	}
	if m.filter.PostedWithin > 0 {
		on = append(on, fmt.Sprintf("filter %q", FormatDuration(m.filter.PostedWithin)))
	}
	if m.filter.DuplicatesOnly {
		on = append(on, "duplicates only")
	}
	if m.filter.Vendor != "" {
		on = append(on, fmt.Sprintf("vendor %q", m.filter.Vendor))
	}
	return strings.Join(on, ", ")
}

// filterKeys are the keys that change a filter, listed whether or not it is on.
const filterKeys = "Keys: / f D alt-v"

// hiddenByFilterLine is the message for when the filters hide every route.
func (m model) hiddenByFilterLine() string {
	return fmt.Sprintf("All %d routes are hidden by the filter (%s). %s", len(m.routes), m.filtersOn(), filterKeys)
}

// filteredByLine is the line above the table while a filter is on and some routes are shown; "" when none is.
func (m model) filteredByLine(shown int) string {
	if !m.filter.Active() {
		return ""
	}
	return fmt.Sprintf("Filtered by (%s): showing %d of %d routes. %s", m.filtersOn(), shown, len(m.routes), filterKeys)
}

// table is the whole table, whatever the terminal's height.
func (m model) table() string { return m.tableIn(0) }

// tableIn is the table in room lines (0 for no limit). When the routes don't fit
// the rows scroll to keep the highlighted one in view, and the alerts below give
// way before the rows do.
func (m model) tableIn(room int) string {
	if len(m.routes) == 0 && m.openFailed != "" { // nothing is shown because the set was refused, not because it is empty
		return badStyle.Render(m.openFailed) + "\n"
	}
	if len(m.routes) == 0 {
		return styled(lipgloss.NewStyle(), info("No routes yet. Enter one above to compare.")) + "\n" // the blue mark and normal text, like the Last message line
	}
	order := m.ranked()
	if len(order) == 0 && m.filter.DuplicatesOnly {
		return warnStyle.Render("No possible duplicates among the routes shown. Press D to show all routes.") + "\n"
	}
	if len(order) == 0 {
		return warnStyle.Render(m.hiddenByFilterLine()) + "\n"
	}
	ws := m.warnings()
	rowKinds := RowAlerts(ws) // displayed position (from 1) to that row's alert kinds
	verdicts := m.rowVerdicts(order)
	// Two columns sit between Route and Net/hr, each as wide as its busiest row (and gone if empty):
	//   multi-pickup: the pickup mark
	//   alerts: the barbell for a heavy item, then the alert symbols
	anyPickup, alertW := false, 0
	for p, i := range order {
		anyPickup = anyPickup || m.routes[i].MultiPickup
		alertW = max(alertW, BadgesWidth(RowBadges(m.routes[i], rowKinds[p+1], m.settings)))
	}
	fpW := b2i(anyPickup)
	entryW := entryWidth(m.routes, order)
	// Every column ranks its own top routes, best in that column first; and the tie rule's marks. Kept with the ranking.
	tops, affected := m.tableMarks(order)
	cols := tableColumnsAt(m.settings, m.now())
	fitPostedColumn(cols, m.routes, order, m.now())
	hc := m.fromHereColumn(order) // the From Here column, when Here is set: its width and what each row says
	var b strings.Builder
	titleHead := fmt.Sprintf("Routes (%s): ranked by ", m.shown())
	titleSort := titleStyle.Render(m.sort.String())
	if m.sort != DefaultSort { // not net $/hr: the name stands out, in the check colour
		titleSort = sortNameStyle.Render(m.sort.String())
	}
	titleTail := ""
	if hidden := len(m.routes) - len(order); hidden > 0 {
		titleTail += fmt.Sprintf(" (%d hidden by filter)", hidden)
	}
	vendorName := m.vendorRef(order) // the vendor whose routes are marked, and how many there are
	// The title ends with \x00, where assembleTable puts the note on which rows are shown.
	vendorNote := ""
	if vendorName != "" {
		vendorNote = m.vendorTitle(vendorName) // normal text, not the title's bold
	}
	b.WriteString(titleStyle.Render(titleHead) + titleSort + titleStyle.Render(titleTail) + vendorNote + "\x00\n")
	b.WriteString(basisLineRender(m) + "\n") // the cost basis and the miles scope, then how net is worked out (basisline.go)
	// The sorted column's header carries an arrow; widths match the rows below.
	h := func(name string, k SortKey) string {
		if m.sort == k {
			return name + k.Arrow()
		}
		return name
	}
	// The Route column is as wide as the longest route shown (at most the layout's width),
	// so short routes don't leave a gap before the F column.
	routeW := len("Route")
	dups := duplicateNumbers(m.routes, m.routeMode, m.settings.HomeState)
	for _, i := range order {
		routeW = max(routeW, segmentsWidth(routeSegmentsN(m.routes[i], i+1, m.routeMode, m.settings.HomeState, dups[i])))
	}
	if m.norm != normOff {
		routeW = max(routeW, runewidth.StringWidth(m.norm.label()))
	}
	stats := make([]colStats, len(cols))
	for ci, c := range cols {
		var vals []float64 // of the routes still available, unless none are; a time that is unknown is left out
		for _, i := range order {
			if v := c.num(m.routes[i]); !m.routes[i].Closed() && (c.key != SortPosted || v != 0) {
				vals = append(vals, v)
			}
		}
		if vals == nil {
			for _, i := range order {
				if v := c.num(m.routes[i]); c.key != SortPosted || v != 0 {
					vals = append(vals, v)
				}
			}
		}
		stats[ci] = statsOf(vals)
	}
	normLine := ""
	if m.norm != normOff {
		// The row of typical values sits above the headings, laid out exactly like them.
		line := spaces(rankWidth(len(order))) + padRight(m.norm.label(), routeW) + spaces(routeGap) + spaces(entryW+1)
		if fpW > 0 {
			line += spaces(fpW)
		}
		if alertW > 0 {
			line += spaces(b2i(fpW > 0) + alertW)
		}
		for ci, c := range cols {
			// Under the value, not its rank mark; a range too wide for that takes the mark's cell too.
			text := normText(m.norm, stats[ci], c.format, c.w+1)
			if runewidth.StringWidth(text) > c.w {
				line += " " + padLeft(text, c.w+1)
			} else {
				line += " " + padLeft(text, c.w) + " "
			}
		}
		line += hc.blank()
		normLine = line
	}
	adviceHead, adviceBefore, adviceArrow := "A ", "", "" // the advice column's heading: A, or, while it is the sort, A with the small arrow squeezed into the space after it
	if m.sort == SortVerdict {
		adviceHead, adviceBefore, adviceArrow = "A"+VerdictArrow, rankHeader(len(order))+"A", VerdictArrow
	}
	head := fmt.Sprintf("%s%s%-*s", rankHeader(len(order)), adviceHead, routeW, "Route") + strings.Repeat(" ", routeGap) + padLeft(EntryHeader, entryW) + " "
	if fpW > 0 {
		head += padRight(strings.Repeat(MultiPickupMark, b2i(anyPickup)), fpW)
	}
	if alertW > 0 {
		head += strings.Repeat(" ", b2i(fpW > 0)) + padRight(alertHeader, alertW)
	}
	beforeSortArrow, sortArrow := adviceBefore, adviceArrow // the heading up to the ranked column's arrow, and the arrow, which is drawn in amber
	for _, c := range cols {
		cell := fmt.Sprintf(" %*s", c.w+1, h(c.name, c.key))
		if c.key == m.sort && sortArrow == "" {
			sortArrow = c.key.Arrow()
			beforeSortArrow = head + strings.TrimSuffix(cell, sortArrow)
		}
		head += cell
	}
	head += hc.head()
	head += "  Notes"
	// A blank line above the table, then the typical values and the headings as one reversed band.
	band := lipgloss.NewStyle().Reverse(true)
	if line := m.filteredByLine(len(order)); line != "" {
		b.WriteString(warnStyle.Render(line) + "\n") // takes the blank line's place, so the table is no taller
	} else {
		b.WriteString("\n")
	}
	if m.norm != normOff {
		b.WriteString(band.Render(padRight(normLine, lipgloss.Width(head))) + "\n")
	}
	if sortArrow != "" { // the arrow alone is gold. In reverse video the Background is the glyph's colour and the band stays as it is
		bold := band.Bold(true)
		rest := head[len(beforeSortArrow)+len(sortArrow):]
		b.WriteString(bold.Render(beforeSortArrow) + bold.Background(sortArrowColour).Render(sortArrow) + bold.Render(rest) + "\n")
	} else {
		b.WriteString(band.Bold(true).Render(head) + "\n")
	}
	headStr := b.String()
	b.Reset()
	// One row of the table, styled. Only the rows that fit on the screen are drawn (assembleTable): styling every cell of
	// every route took more than half of drawing a screen with a hundred routes.
	row := func(rank int) string {
		i := order[rank]
		r := m.routes[i]
		tie := " "
		if affected[i] {
			tie = "*"
		}
		base := lipgloss.NewStyle()
		gone := r.Closed() // dim every column but the alerts and Net/hr
		switch {
		case gone:
			base = lipgloss.NewStyle().Faint(true)
		case r.ForVehicle(m.settings.Vehicle).Fit == FitNo:
			base = badStyle
		}
		selected := m.mode == modeCommand && rank == m.sel
		pointed := m.pointing() && rank == m.sel // while typing: the route just added or being edited, marked more quietly
		// The selected row is underlined and keeps its colours; only its rank number is a reversed block.
		same := sameBrand(r.Vendor, vendorName)
		renderAs := func(st lipgloss.Style, text string) string {
			if selected {
				st = st.Underline(true)
			}
			if same {
				st = st.Background(vendorTint) // a route of the vendor being marked: the row is tinted
			}
			return st.Render(text)
		}
		routeAs := func(st lipgloss.Style, text string, isVendor bool) string { // the vendor's name alone is blue, not faint
			if same && isVendor {
				st = st.Faint(false).Foreground(vendorInk)
			}
			return renderAs(st, text)
		}
		render := func(text string, red bool) string {
			if red {
				return renderAs(badStyle, text)
			}
			return renderAs(base, text)
		}
		// A rank is gray. No rank leaves the cell plain.
		rankMark := func(n int) string {
			if n == 0 {
				return render(" ", false)
			}
			return renderAs(rankStyle, Superscript(n))
		}
		segs := routeSegmentsN(r, i+1, m.routeMode, m.settings.HomeState, dups[i])
		route := ""
		routeBase := base
		if gone { // a closed route's name is struck through
			routeBase = base.Strikethrough(true)
		}
		for _, sg := range segs {
			if sg.dim {
				route += routeAs(routeBase.Faint(true), sg.text, sg.vendor)
			} else {
				route += routeAs(routeBase, sg.text, sg.vendor)
			}
		}
		route += routeAs(base, strings.Repeat(" ", routeW-segmentsWidth(segs)), false)
		// Pickup: the multi-pickup mark.
		fp := ""
		if anyPickup {
			if r.MultiPickup {
				fp += render(MultiPickupMark, false)
			} else {
				fp += render(" ", false)
			}
		}
		// Alerts: each symbol in its level's colour (LevelFor).
		alertCells, alertN := "", 0
		for _, bd := range RowBadges(r, rowKinds[rank+1], m.settings) {
			switch {
			case bd.Dim:
				alertCells += render(bd.Text, false) // the count of alerts left out: plain text; the superscript marks it
			default:
				alertCells += renderAs(bd.Level.style(), bd.Text)
			}
			alertN += bd.Width()
		}
		alertCells += render(strings.Repeat(" ", alertW-alertN), false)

		cmpMark := " " // A, the route marked to compare with another
		if m.markedA(i) {
			cmpMark = "A"
		}
		gap := render(" ", false)
		rankCell := render(fmt.Sprintf("%-*d%s", rankDigits(len(order)), rank+1, tie)+cmpMark, false) + gap
		if selected || pointed {
			rankCell = lipgloss.NewStyle().Reverse(true).Render(fmt.Sprintf("%-*d%s", rankDigits(len(order)), rank+1, tie)) + render(cmpMark, false) + gap
		}
		adviceCell := verdicts[rank+1] // the advice column: the icon in the colour of Take, Fair or Skip
		if gone && adviceCell.ok {     // a closed route's verdict is hollow
			rankCell += closedAdviceIconCell(adviceCell.v, renderAs)
		} else {
			rankCell += adviceIconCell(adviceCell.v, adviceCell.ok, renderAs)
		}
		line := rankCell + route + render(strings.Repeat(" ", routeGap), false)
		line += renderAs(dimStyle, padLeft(entryText(r), entryW)) + render(" ", false) // the order entered
		if fpW > 0 {
			line += fp
		}
		if alertW > 0 {
			line += render(strings.Repeat(" ", b2i(fpW > 0)), false) + alertCells
		}
		for _, c := range cols {
			text := c.format(c.num(r))
			pad := render(spaces(1+c.w-runewidth.StringWidth(text)), false)
			// A coloured value takes the colour of its alert: the Net/hr cell from the row's money alerts, the
			// delivery count from "many deliveries".
			cell := render(text, false)
			lv, coloured := AlertLevel(0), false
			if c.key == SortNetPerHour {
				lv, coloured = MoneyCellLevel(rowKinds[rank+1], r, m.settings)
				if gone {
					cell = renderAs(lipgloss.NewStyle(), text) // Net/hr stays as bright as the alerts
				}
			} else if c.level != nil && !gone {
				lv, coloured = c.level(r)
			}
			if coloured {
				cell = renderAs(lv.style(), text)
			}
			if c.small {
				cell = renderAs(dimStyle, text)
			}
			if c.key == SortPay && !gone {
				cell = renderAs(lipgloss.NewStyle().Reverse(true), text) // the exact amount is how a gig is found in the Roadie app
			}
			// A value that moved when the offer was revised (revisions.go) gets a small arrow in the space before it,
			// green for up and red for down.
			if dir := c.Change(r); dir != 0 && runewidth.StringWidth(text) <= c.w {
				mark := badStyle
				if dir > 0 {
					mark = okStyle
				}
				pad = render(spaces(c.w-runewidth.StringWidth(text)), false) + renderAs(mark, Arrow(dir))
			}
			line += pad + cell
			line += rankMark(tops[c.key][i])
		}
		line += hc.cell(i, renderAs)
		line += render("  ", false)
		for i, n := range notesIn(r.ForVehicle(m.settings.Vehicle), m.settings.Units) {
			if i > 0 {
				line += render(", ", false)
			}
			line += render(n.text, n.red)
		}
		return line
	}
	if len(affected) > 0 {
		b.WriteString(dimStyle.Render(fmt.Sprintf("* within $%.2f of another route, so the shorter duration ranks first", TieTolerance)) + "\n")
	}
	sel := m.selectedRow() // the selected row's position, from 1; 0 when no row is selected. While typing, the one the table points at
	if !m.alertsInPanel {  // otherwise they are the Alerts tab's
		if len(ws) > 0 {
			b.WriteString(titleStyle.Render("Alerts:") + "\n")
		}
		b.WriteString(alertLines(ws, m.alertsAll, sel))
	}
	return assembleTable(headStr, len(order), row, b.String(), sel-1, room)
}

// assembleTable joins the head, the rows and the tail in room lines (0 for no
// limit), cutting the tail and then scrolling the rows around the selected one
// (sel, from 0; -1 for none) if they don't fit. The head's \x00 takes a note of
// which rows are shown. There are count rows, and row draws one (from 0): only
// the ones shown are drawn.
func assembleTable(head string, count int, row func(int) string, tail string, sel, room int) string {
	note := ""
	start, n := 0, count
	headLines, tailLines := strings.Count(head, "\n"), strings.Count(tail, "\n")
	if room > 0 && headLines+count+tailLines > room {
		minRows := min(3, count)
		if keep := max(room-headLines-minRows, 0); tailLines > keep {
			tail = strings.Join(strings.SplitAfter(tail, "\n")[:keep], "")
			tailLines = keep
		}
		n = min(max(room-headLines-tailLines, 1), count)
		start = min(max(sel-n/2, 0), count-n)
		note = dimStyle.Render(fmt.Sprintf(" · (rows %d-%d of %d)", start+1, start+n, count))
	}
	rows := make([]string, n)
	for p := range rows {
		rows[p] = row(start + p)
	}
	return strings.Replace(head, "\x00", note, 1) + strings.Join(rows, "\n") + "\n" + tail
}

// alertLines lists the warnings under the table: each starts with its symbol in the
// colour it has in the table, and the text is in the default colour. The lines about
// the selected row (sel, from 1; 0 for none) are set in bold so they stand out as the
// highlight moves down the table. Unless all is set, only the first maxWarningLines
// are listed, plus any about the selected row, then a count of the rest.
func alertLines(ws []Warning, all bool, sel int) string {
	about := func(w Warning) bool {
		for _, r := range w.Ranks {
			if r == sel {
				return true
			}
		}
		return false
	}
	var b strings.Builder
	hidden := 0
	for i, w := range ws {
		if !all && i >= maxWarningLines && !about(w) {
			hidden++
			continue
		}
		text := " " + w.Text
		if about(w) {
			text = lipgloss.NewStyle().Bold(true).Render(text)
		}
		b.WriteString(w.Level.style().Render(w.Kind.Symbol()) + text + "\n")
	}
	if hidden > 0 {
		b.WriteString(reviewStyle.Render(alertHeader) + fmt.Sprintf(" …and %d more to review (v shows all)\n", hidden))
	}
	return b.String()
}

func helpText(dir string) string {
	return `Enter a route: pay, miles, duration, deliveries and fit are required.
The rest is optional and shows up as notes when you compare.

  Duration       1h:30m, 1h30m, 1:30, 5 39 (5h39m), 90m or just 45
  Posted         when it was added (filled in with the time when you leave Pay; blank is also now); type 1:45pm or 11/1 9am to change it
  Carrier        optional; the delivery company (Roadie, DoorDash...), first in the form; a (add) starts a new route on Vendor and
                 with the last carrier used (typing replaces it)
  Vendor         optional; under Carrier. Carrier, Vendor, Origin, Destination and Fit show
                 gray suggestions as you type (from your saved sets; easy, tight, no, unsure); Tab takes one
  Fit            required: easy, tight, no / does not fit, or unsure / not known (e / t / n / u); starts as easy.
                 Any fit can be confirmed (the flag after it, or F in the table)
  Multi-pickup   y or n
  Notes          optional free text about the gig, last in the form on a line of its own; shows in the table as ✎, and M shows it on the status line
  Items          how many (optional); Heaviest lb comes next, flagged heavy from 50 lb
  Total lb       the weight of everything (optional)
  Max dim in     the longest side of the largest item, inches (optional)
  From home     the drive to the origin, miles and time together (12.3 mi 25m), on top of the route (optional).
                 Left blank, it is looked
                 up as road miles on OpenStreetMap from home (set on the costs screen, g) or from where
                 you are (l, in command mode, takes the highlighted route's destination; L goes home). A looked-up
                 number shows as ~12mi in the notes. With a vendor and an origin it is
                 measured to the vendor's shop in that city, else the city's centre; V says the shop is the
                 wrong one and looks for the next. Just after the Origin label an icon says how exactly the
                 end was located (📍 the shop's street address, 📮 a ZIP's centre, 🚕 the city's centre), and the
                 line under the value says what: the shop's street address, "ZIP 21032" or "city centre".
  To home       the drive from the destination home, miles and time together; looked up the same way. From home
                and To home only show their values, so the cursor skips them.
  Home          your home as set on the costs screen (read-only). An icon just after its label, and after Here's and Origin's, says how
                exactly the place was located: 📍 a street address, 📮 a ZIP's centre, 🚕 a city's centre, ⚠ not
                found; it starts as what was entered and is corrected when the map lookup lands.
  Here          where you are now, kept on this computer until you change it (never saved in a set), with when
                you set it. From here and To here, beside it, only show the drive from Here to the origin and
                from the destination to Here, measured for one row by h in the table; yellow "stale" when the
                measurement is old or from another Here. They are the first to go on a short screen; then the Vehicle line and Notes (the title line then flags notes with ✎, and M shows them on the status line).

Net is pay minus what the miles cost you (the basis, x), and Net/hr spreads it over the time. Which
miles is the miles scope (m): the route's own, plus none (the default, so a route's net does not
depend on where you are or go home to), the drive from home to the pickup, the drive home from the
destination, or the longer of those two. The IRS rate already includes fuel, so net uses one basis,
never gas on top of the IRS rate.

In the table, ⇶ marks a multi-pickup route and H a heavy one (heaviest item
` + fmt.Sprintf("%d", HeavyLb) + ` lb or more). H and its note turn red over ` + fmt.Sprintf("%g", RedHeavyLb) + ` lb.

Routes are ranked best first. The top route is green. When two routes are
within $` + fmt.Sprintf("%.2f", TieTolerance) + ` of each other on the ranking value, the shorter one
ranks first and both get a *. Routes that do not
fit the vehicle are red and always rank last.

Esc switches to command mode (a or Enter goes back to the form):

  ↑ ↓    select a route        e   edit it        d   delete it
  Ctrl+A turn autosave off and on (also Alt+A; the set line shows which, 💾 or ✏️, and blinks when a save happens; once the set has been saved by hand it saves after each route added or edited, each bid or fit confirm, each close or reopen (u), each V, and each delete, cut or paste)
  U      undo the last saved action: the routes go back as they were and the set is saved again, one action
         at a time (up to 20); only saved actions can be undone
  y X P  copy, cut and paste a route. The clipboard is kept while you open another set, so a route
         moves between sets: X, w, o (the other set), P, w. P again makes another copy; y also
         works in the all-sets view
  ctrl+x close the route now and save the set (in the form it adds or updates the route first)
  s, S   change the ranking forward or back, in the order of the table's columns: net $/hr (the
         first), $/hr, pay, net, miles, dur, deliveries, $/mile, $/delivery.
         An arrow marks the ranked column: ▼ biggest first, ▲ smallest first
         (miles, dur and deliveries put the fewest or shortest first)
  №   (right after Route) the order the route was entered in its set, to find it in the source material;
      one cell wide, growing with the numbers
  Two columns then sit side by side before Net/hr, each only as wide as it needs:
    ⇶   a multi-pickup route
    ⚠   ☍ for a heavy item, then a symbol for each thing to review (yellow, red when it is wrong
      or over a limit: net pay under ` + fmt.Sprintf("$%.0f", NetPerHourBad) + `/hr, a heaviest item over 100 lb, travel leaving under half the pay);
      every symbol has a line below
  The alerts are things to review, not errors; the route is still counted. Each also has a
  line in the Alerts tab under the table, in row order (by the lowest row it is about):
    ⧉ may be a duplicate (3 of pay, miles, duration, deliveries match)
    $ low net pay: under ` + fmt.Sprintf("$%.0f", NetPerHourWarn) + `/hr (yellow), under ` + fmt.Sprintf("$%.0f", NetPerHourBad) + `/hr (red); the Net/hr cell is coloured too
    $ (gold) pay far above the others: check it
    ↯ implausible speed        ⧖ too few minutes per delivery
    ☈ fit contradicts the load: a very heavy item on an easy fit, or more items than the active vehicle holds
      (the Prius v: ` + fmt.Sprint(MaxItemsInCar) + `, other boxes in proportion), or a heavy item on a multi-pickup route
    ⇅ outside the norm: far above or below the rest in miles, duration or deliveries
    ☍ (red) details that cannot be true: the heaviest item outweighs the total
    ⋮ many deliveries (over ` + fmt.Sprint(ManyDeliveries) + `, or more: ` + fmt.Sprintf("%g", VendorManyFactor) + ` × the vendor's usual)    ⇢ travel leaves under ` + fmt.Sprintf("%.0f%%", TravelWarnKept*100) + ` of the pay (red under ` + fmt.Sprintf("%.0f%%", TravelBadKept*100) + `)
    ↻ origin and destination are the same     ? a top route with no fit or heaviest item
    ∅ missing required info (a route with no posted time)
    ⊟ (yellow) a tight fit      ⊘ (red) does not fit: marked no, or an item longer or a load heavier
      than the active vehicle takes (the Vehicles screen). A marked one ranks below every other, even the closed
    ⚑ (blue) a bid you offered   ⚑ (green) the bid was accepted   ⚑ (red) it was denied (b B z, or Space on the form's flags)
  A row shows at most ` + fmt.Sprint(MaxAlertCells) + ` cells: more than that shows what fits in ` + fmt.Sprint(MaxAlertCells-unseenWidth) + ` and a ⁺ and digit: how many
  alerts are left out (see them all below). Red alerts come first, so one is always shown
  ↑ ↓    move the highlight; the form at the top shows that route's details
  :      the command palette (also Ctrl+P, in the form too, except under go run in VS Code, which keeps
         it): type part of a command's name, ↑ ↓ to choose, Enter to run it. Every command here is in it
  b B z  mark a bid on the highlighted route: b you offered one (🙋), B it was accepted (🤝, which also marks it
         offered), z it was denied (🙅, likewise; a bid is accepted or denied, never both). The key asks for the time (prefilled with now; Enter takes it, or type one on the day it was
         posted, or with a date). A bid is marked after the route was posted, an acceptance is at or after the
         offer, and a closed route takes none. A flag already set asks "Clear it?" first: Enter or y clears,
         Esc keeps. Shown as a ⚑ alert, in the notes, and after the Carrier in the form as one time (Tab from Carrier
         steps through them before Vendor; Space sets now)
  F      confirm the fit: mark that the highlighted route's fit was checked (now; F again clears it). A tight
         fit's ⊟ alert turns green and a ? (unknown) fit's, magenta with its Net/hr until then, goes green;
         an easy fit has no alert, and one that is no stays one. In the form it is the flag after Fit (Space sets now)
  u      close the highlighted route (taken, or no longer on offer) and say when:
         Enter takes now, or type a time (3:45pm, 15:45; on the day it was posted) or a
         date and time (11/2 3:45pm). It sinks to the bottom, struck through and dim apart from its alerts
         and Net/hr, and u again reopens it. Every route closes by itself at 23:59:59 on
         the day it was posted (noted auto-closed), unless it was reopened
  O      open every saved set together in the table, each route noting its set,
         replacing the routes on screen like any other open (it asks first if they
         are unsaved). Several sets are read-only: add, edit, delete, mark closed and
         save are refused; o opens one set to edit
  FORM / TABLE  the badge above the form says where the keys go: FORM (green) you are typing a route, TABLE (cyan)
         you are selecting one. After an add the table points at the new route while the form waits for the next
  1 2 3 4  the panel under the table has four tabs: 1 Analysis (the default: the verdict), 2 Alerts (with their count), 3 Activity (every
         message, newest first, with their count; a yellow ◆N block counts those that came while another tab was showing,
         and the tab blinks when one arrives), 4 Working (how the highlighted route's net pay is worked
         out). 1 Analysis is the verdict for the highlighted route, its alerts and how it compares with its vendor's and
         carrier's other offers. The key of the tab shown goes back to Analysis. PgUp and PgDn scroll the tab
  v      make the panel taller for more lines (again for the usual size); the last message is always
         shown on the line under the panel. Alerts about the selected row are set in bold
  n      the row above the headings: the median of each column, then the middle half
         where it fits (the median where it does not), then the mean, then off
  D      show only the routes that may be duplicates (a toggle; f keeps the posted filter)
  Del    turns yellow over ` + fmt.Sprint(ManyDeliveries) + ` deliveries (more for a vendor whose usual is over ` + fmt.Sprint(int(float64(ManyDeliveries)/VendorManyFactor)) + `: ` + fmt.Sprintf("%g", VendorManyFactor) + ` × it, from ` + fmt.Sprint(MinGroupN) + ` offers)
  ¹ ² ³  a gray superscript after a value ranks the ` + fmt.Sprint(TopRoutesMarked) + ` best routes in that column
         (fewest or shortest for miles, dur, deliveries), whatever the ranking
         is. A route that does not fit is never ranked.
  r      switch the Route column between the origin as initials (S,VA→FortGeorgeG.Meade)
         and both places in full without spaces (Sterling,VA→FortGeorgeG.Meade).
         Your home state (the g screen) is left out; any other state is two letters
  g      costs: vehicle mpg, gas price, the IRS mileage rate and a wear allowance. The cost you are
         on shows where its number comes from. The table at the bottom always lists what is done
         now and then (auto or manual, how often, last done, next due, in words; yellow when due),
         with the rows for the cost you are on marked ▸. Ctrl+G updates that cost now (the gas
         price) or says where to check; Ctrl+T marks it checked today
  x      net pay basis (what a mile costs): Vehicle + tax (the default: gas and wear, less the tax
         the pay owes), Vehicle, IRS rate, Gas only; the line under the title says which is on
         ("Basis(1/4), ...")
  m      miles scope, apart from the basis: route only (the default), route + longer leg, route +
         from home, route + to home, route + from here (the route's own miles and time, plus the drive
         that is named)
  H      Here from the phone: read its location over USB (adb, on this computer) and use it. picr also
         does this at startup when Here is empty. A fix over 10 minutes old is reported, not used
  h      Here: measure the highlighted row again, the drive from Here to its origin and from its
         destination back. While Here is set (typed, or from the phone) the routes that could still
         be a pick are measured from it at once (every available Take, and the top three rows when
         Take or Fair; a Skip only by h) and net, verdict and alerts count the drive to the pickup; with no Here they count the route's own miles and there is no
         travel alert. In the form, Ctrl+G measures the route being edited. A new Here clears the
         measurements and measures them again. Here is kept in memory only
  A      analysis of every saved offer: summary with taxes, what to take, what to watch for, the
         best time to look, whether short or long routes pay better (per vendor too), and a
         breakdown by carrier, vendor, origin, hour, weekday and length
  f      filter: show only routes posted in the last so long, like 2h or 90m (blank clears)
  w      save (asks for a name the first time)
  W      save as a new name    o   open a set or folder (Space marks several)
  N      new session: clear the routes and forget the open set, so saving
         asks for a name and never overwrites a saved set; the cursor goes
         to the form, on Vendor, ready for the first route      q   quit

In the form, ? in an empty field (or F1) opens this help. Ctrl+C quits.
A * after the set name means unsaved changes. A warning under the set name
means the costs were last saved over ` + fmt.Sprint(CostsStaleMonths) + ` months ago; open g and save to clear it.

` + hotkeyHelp() + `Saved sets live in ` + displayDir(dir) + `

Press any key to go back.
`
}

// changeNote is formChange for the route the form shows, for the fields that carry it; "" for the rest and while a value
// is being typed (it would no longer be the saved one).
func (m model) changeNote(ins []textinput.Model, field int) string {
	if m.mode == modeForm || (field != fPay && field != fMiles && field != fDuration) {
		return ""
	}
	r, ok := m.shownRoute()
	if !ok {
		return ""
	}
	return formChange(r, field)
}
