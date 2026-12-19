package main

import (
	"encoding/json"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestAChangeToTheTermsKeepsTheOldTermsAndTheNew(t *testing.T) {
	at := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
	prev := Route{Pay: 38.09, Miles: 10, Duration: time.Hour, PostedAt: at.Add(-time.Hour)}
	next := prev
	next.Pay = 42.52
	got := Revised(prev, next, at)
	if len(got.Revisions) != 2 || got.Revisions[0].Pay != 38.09 || !got.Revisions[0].From.Equal(prev.PostedAt) ||
		got.Revisions[1].Pay != 42.52 || !got.Revisions[1].From.Equal(at) {
		t.Fatalf("revisions = %+v", got.Revisions)
	}
	again := got
	again.Pay = 44
	if n := len(Revised(got, again, at.Add(time.Hour)).Revisions); n != 3 {
		t.Errorf("a second change gives %d revisions, want 3", n)
	}
}

func TestAnEditThatLeavesTheTermsAloneKeepsNoRevision(t *testing.T) {
	prev := Route{Pay: 10, Miles: 5, Duration: time.Hour}
	next := prev
	next.Notes = "cold items"
	if got := Revised(prev, next, time.Now()); len(got.Revisions) != 0 {
		t.Errorf("revisions = %+v", got.Revisions)
	}
}

func TestRevisionsSurviveSavingAndLoading(t *testing.T) {
	r := Revised(Route{Pay: 1, Miles: 1, Duration: time.Hour}, Route{Pay: 2, Miles: 1, Duration: time.Hour}, time.Now())
	b, _ := json.Marshal(r)
	var back Route
	if err := json.Unmarshal(b, &back); err != nil || len(back.Revisions) != 2 {
		t.Fatalf("err %v, revisions %+v", err, back.Revisions)
	}
}

func TestTheTableMarksAChangedValueWithAnArrowGreenForUpAndRedForDown(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	at := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
	r := Route{Pay: 38.09, Miles: 10, Duration: time.Hour, Deliveries: 1}
	next := r
	next.Pay, next.Miles = 42.52, 8
	next = Revised(r, next, at)
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{next}
	table := m.table()
	plain := plainText(table)
	if !strings.Contains(plain, "▲$42.52") || !regexp.MustCompile("▼[$0-9]").MatchString(plain) {
		t.Errorf("pay up and miles down are marked:\n%s", plain)
	}
	if !strings.Contains(table, okStyle.Render("+$4.43▲")) && !strings.Contains(table, okStyle.Render("▲")) {
		t.Errorf("the up arrow is not styled:\n%q", table)
	}
	m.routes = []Route{r}
	if p := plainText(m.table()); regexp.MustCompile("[▲▼][$0-9]").MatchString(p) {
		t.Errorf("an unchanged route has no arrows:\n%s", p)
	}
}

func TestAColumnChangeSaysWhichWayAndHowFar(t *testing.T) {
	col := tableColumns(Settings{})[4] // Pay
	prev := Route{Pay: 38.09, Miles: 10, Duration: time.Hour}
	next := prev
	next.Pay = 42.52
	next = Revised(prev, next, time.Now())
	if dir, d := col.Change(next); dir != 1 || d != "$4.43" {
		t.Errorf("change = %d %q", dir, d)
	}
}
