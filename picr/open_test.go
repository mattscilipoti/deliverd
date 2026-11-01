package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func oneRoute(pay float64) []Route {
	return []Route{{Pay: pay, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "Bowie, MD"}}
}

// openModel has sets monday and tuesday at the top, and demo/a, demo/b and demo/deep/c below, in command mode.
func openModel(t *testing.T) model {
	t.Helper()
	m := newModel(Store{Dir: t.TempDir()})
	for name, pay := range map[string]float64{"monday": 50, "tuesday": 60, "demo/a": 70, "demo/b": 80, "demo/deep/c": 90} {
		if err := m.store.Save(name, oneRoute(pay)); err != nil {
			t.Fatal(err)
		}
	}
	m.enterCommandMode()
	return m
}

func TestSetPathsStayInsideTheSetsDirectory(t *testing.T) {
	for _, bad := range []string{"../x", "a/../b", "/etc/x", "a//b", ".hidden", "a/.b", "a/b/c/d", ""} {
		if _, err := ValidateSetPath(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	for _, ok := range []string{"monday", "demo/a", "demo/deep/c"} {
		if got, err := ValidateSetPath(ok); err != nil || got != ok {
			t.Errorf("%q: %q, %v", ok, got, err)
		}
	}
	if err := (Store{}).Save("x", oneRoute(1)); err == nil {
		t.Error("saving with no directory must fail, not write to the current one")
	}
}

func TestListDirGivesFoldersAndSetsAndSkipsHiddenOnes(t *testing.T) {
	m := openModel(t)
	dirs, sets, err := m.store.ListDir("")
	if err != nil || strings.Join(dirs, ",") != "demo" || strings.Join(sets, ",") != "monday,tuesday" {
		t.Errorf("top: %v %v %v", dirs, sets, err)
	}
	dirs, sets, _ = m.store.ListDir("demo")
	if strings.Join(dirs, ",") != "deep" || strings.Join(sets, ",") != "a,b" {
		t.Errorf("demo: %v %v", dirs, sets)
	}
	if _, _, err := m.store.ListDir("../.."); err == nil {
		t.Error("a folder outside the sets directory must be refused")
	}
	if names, _ := m.store.List(); strings.Join(names, ",") != "monday,tuesday" {
		t.Errorf("O and the old list still see only the top level: %v", names)
	}
}

func TestOpenListsFoldersFirstAndOpensASetFromOneToEdit(t *testing.T) {
	m := openModel(t)
	m = typeInto(m, "o")
	if m.mode != modeOpen || len(m.openEntries) != 3 || m.openEntries[0].kind != openFolder || m.openEntries[0].name != "demo" {
		t.Fatalf("mode %v, entries %+v", m.mode, m.openEntries)
	}
	v := plainText(m.View())
	for _, want := range []string{"▸ demo/", "[ ] monday", "[ ] tuesday"} {
		if !strings.Contains(v, want) {
			t.Errorf("the dialog should show %q:\n%s", want, v)
		}
	}
	m = press(m, tea.KeyEnter) // into demo
	if m.openDir != "demo" || m.openEntries[0].kind != openUp || !strings.Contains(plainText(m.View()), "Open: the saved sets / demo") {
		t.Fatalf("dir %q, entries %+v", m.openDir, m.openEntries)
	}
	m = press(m, tea.KeyDown) // deep/
	m = press(m, tea.KeyDown) // a
	m = press(m, tea.KeyEnter)
	if m.mode != modeCommand || m.setName != "demo/a" || m.viewAll || len(m.routes) != 1 || m.routes[0].Pay != 70 {
		t.Fatalf("mode %v, set %q, %+v", m.mode, m.setName, m.routes)
	}
	// One set opened from a folder is editable and saves back into that folder.
	m.routes[0].Pay = 71
	m = typeInto(m, "w")
	if got, _ := m.store.Load("demo/a"); m.err != nil || got[0].Pay != 71 {
		t.Errorf("err %v, saved %+v", m.err, got)
	}
	if m.store.Exists("a") {
		t.Error("it must not have been saved at the top level")
	}
	// Back at the dialog, it starts in that folder.
	m = typeInto(m, "o")
	if m.openDir != "demo" {
		t.Errorf("the dialog should start where the open set is: %q", m.openDir)
	}
	m = press(m, tea.KeyLeft)
	if m.openDir != "" {
		t.Errorf("left goes up: %q", m.openDir)
	}
}

func TestMarkSomeSetsAcrossFoldersAndOpenThemTogetherReadOnly(t *testing.T) {
	m := openModel(t)
	m = typeInto(m, "o")
	m = press(m, tea.KeyDown) // monday
	m = typeInto(m, " ")      // mark it; the cursor moves on to tuesday
	if !m.openMarked["monday"] || m.openEntries[m.openSel].name != "tuesday" {
		t.Fatalf("marked %v, cursor %q", m.openMarked, m.openEntries[m.openSel].name)
	}
	m = press(m, tea.KeyUp)
	m = press(m, tea.KeyUp) // demo/
	m = press(m, tea.KeyRight)
	m = typeInto(m, "a") // every set in demo
	if len(m.openMarked) != 3 || !m.openMarked["demo/a"] || !m.openMarked["demo/b"] {
		t.Fatalf("marked %v", m.openMarked)
	}
	m = typeInto(m, "a") // again unmarks that folder's sets
	if len(m.openMarked) != 1 {
		t.Errorf("a again should unmark them: %v", m.openMarked)
	}
	m = typeInto(m, "a")
	m = press(m, tea.KeyDown) // deep/
	m = press(m, tea.KeyDown) // a
	m = press(m, tea.KeyDown) // b
	m = typeInto(m, " ")      // unmark b
	if !strings.Contains(plainText(m.View()), "Enter open the 2 marked together") {
		t.Errorf("the dialog should say what Enter does:\n%s", plainText(m.View()))
	}
	m = press(m, tea.KeyEnter)
	if !m.viewAll || len(m.routes) != 2 || m.mode != modeCommand {
		t.Fatalf("viewAll %v, %d routes, mode %v, err %v", m.viewAll, len(m.routes), m.mode, m.err)
	}
	sets := map[string]bool{}
	for _, r := range m.routes {
		sets[r.Set] = true
	}
	if !sets["monday"] || !sets["demo/a"] || sets["demo/b"] {
		t.Errorf("sets shown: %v", sets)
	}
	if line := plainText(m.setLine()); !strings.Contains(line, "2 selected sets together, read-only") {
		t.Errorf("set line = %q", line)
	}
	m = typeInto(m, "e")
	if !strings.Contains(m.status, "Read-only") {
		t.Errorf("editing must be refused: %q", m.status)
	}
	m = typeInto(m, "O") // back to what was there
	if m.viewAll {
		t.Error("O goes back")
	}
}

func TestOpeningFromAnEmptyStoreSaysSo(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.enterCommandMode()
	if m = typeInto(m, "o"); m.mode == modeOpen || !strings.Contains(m.status, "No saved sets yet") {
		t.Errorf("mode %v, status %q", m.mode, m.status)
	}
}

func TestTheRoutesHeaderSaysWhatIsOpenAndHowMuchOfIt(t *testing.T) {
	m := openModel(t)
	title := func() string { return plainText(strings.Split(m.table(), "\n")[0]) }
	if got := title(); got != "Routes (unsaved:0 files,0 routes): ranked by net $/hr" && !strings.Contains(m.table(), "No routes yet") {
		t.Errorf("empty = %q", got)
	}
	m.routes = oneRoute(50)
	if got := title(); got != "Routes (unsaved:0 files,1 route): ranked by net $/hr" {
		t.Errorf("unsaved = %q", got)
	}
	m.openSet("demo/a")
	if got := title(); got != "Routes (demo/a:1 file,1 route): ranked by net $/hr" {
		t.Errorf("one set = %q", got)
	}
	m = typeInto(m, "O")
	if got := title(); got != "Routes (all saved sets:2 files,2 routes): ranked by net $/hr" {
		t.Errorf("all = %q", got)
	}
	m = typeInto(m, "O")
	m.openMarked = map[string]bool{"demo/a": true, "demo/b": true, "monday": true}
	next, _ := m.showSets(m.markedSets(), "3 selected sets")
	m = next.(model)
	if got := title(); got != "Routes (3 selected sets:3 files,3 routes): ranked by net $/hr" {
		t.Errorf("selection = %q", got)
	}
}

func TestOOpensAnotherSetFromTheAllSetsView(t *testing.T) {
	m := openModel(t)
	m.routes = oneRoute(1) // unsaved work
	m = typeInto(m, "O")
	if !m.viewAll || !m.unsaved() || !strings.HasSuffix(plainText(m.setLine()), "*") && !strings.Contains(plainText(m.setLine()), " *") {
		t.Fatalf("viewAll %v, unsaved %v, line %q", m.viewAll, m.unsaved(), m.setLine())
	}
	// o works there; picking one set would drop the unsaved routes put aside, so it asks first.
	m = typeInto(m, "o")
	if m.mode != modeOpen {
		t.Fatalf("o should open the dialog from the all-sets view: mode %v", m.mode)
	}
	m = press(m, tea.KeyDown) // monday
	m = press(m, tea.KeyEnter)
	if m.mode != modeConfirm || !m.viewAll {
		t.Fatalf("mode %v, viewAll %v: should ask before dropping the unsaved routes", m.mode, m.viewAll)
	}
	m = typeInto(m, "y")
	if m.viewAll || m.setName != "monday" || m.stash != nil || len(m.routes) != 1 || m.routes[0].Pay != 50 {
		t.Errorf("viewAll %v, set %q, %+v", m.viewAll, m.setName, m.routes)
	}
	// With nothing unsaved it simply opens, and a new session does too.
	m = typeInto(m, "O")
	m = typeInto(m, "o")
	m = press(m, tea.KeyDown)
	m = press(m, tea.KeyDown) // tuesday
	if m = press(m, tea.KeyEnter); m.mode != modeCommand || m.setName != "tuesday" || m.viewAll {
		t.Errorf("mode %v, set %q, viewAll %v", m.mode, m.setName, m.viewAll)
	}
	m = typeInto(m, "O")
	if m = typeInto(m, "N"); m.viewAll || m.setName != "" || len(m.routes) != 0 {
		t.Errorf("N from the all-sets view starts a new session: viewAll %v, %+v", m.viewAll, m.routes)
	}
}

func TestOpeningAGroupFromTheAllSetsViewKeepsTheRoutesPutAside(t *testing.T) {
	m := openModel(t)
	m.routes = oneRoute(1)
	m = typeInto(m, "O")
	m = typeInto(m, "o")
	m = typeInto(m, "a") // everything at the top level
	if m = press(m, tea.KeyEnter); !m.viewAll || m.stash == nil || m.stash.routes[0].Pay != 1 {
		t.Fatalf("viewAll %v, stash %+v", m.viewAll, m.stash)
	}
	if m = typeInto(m, "O"); m.viewAll || m.routes[0].Pay != 1 {
		t.Errorf("O should still bring back the first routes: %+v", m.routes)
	}
}

func TestQuittingFromTheAllSetsViewStillAsksAboutUnsavedRoutesPutAside(t *testing.T) {
	m := openModel(t)
	m.routes = oneRoute(1)
	m = typeInto(m, "O")
	if m = typeInto(m, "q"); m.mode != modeConfirm || !strings.Contains(m.confirmPrompt, "Quit and discard") {
		t.Errorf("mode %v, prompt %q", m.mode, m.confirmPrompt)
	}
}
