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

func TestTheTableMarksOnlyPayMilesAndTimeWithASkinnyArrowGreenForUpAndRedForDown(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	r := Route{Pay: 38.09, Miles: 10, Duration: time.Hour, Deliveries: 1}
	next := r
	next.Pay, next.Miles = 42.52, 8
	next = Revised(r, next, time.Now())
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{next}
	table := m.table()
	plain := plainText(table)
	if !strings.Contains(plain, "↑$42.52") || !regexp.MustCompile("↓[0-9]").MatchString(plain) || strings.Count(plain, "↑")+strings.Count(plain, "↓") != 2 {
		t.Errorf("pay up and miles down are marked, and nothing else:\n%s", plain)
	}
	if !strings.Contains(table, okStyle.Render("↑")) || !strings.Contains(table, badStyle.Render("↓")) {
		t.Errorf("up is green, down is red:\n%q", table)
	}
	m.routes = []Route{r}
	if p := plainText(m.table()); strings.ContainsAny(p, "↑↓") {
		t.Errorf("an unchanged route has no arrows:\n%s", p)
	}
}

func TestTheFormShowsTheArrowTheDeltaSymbolAndTheSizeAfterAChangedField(t *testing.T) {
	prev := Route{Pay: 38.09, Miles: 10, Duration: time.Hour, Deliveries: 1}
	next := prev
	next.Pay, next.Miles, next.Duration = 42.52, 8, 45*time.Minute
	next = Revised(prev, next, time.Now())
	for field, want := range map[int]string{fPay: "↑ Δ$4.43", fMiles: "↓ Δ2", fDuration: "↓ Δ15m"} {
		if got := plainText(formChange(next, field)); got != want {
			t.Errorf("field %d: %q, want %q", field, got, want)
		}
	}
	if formChange(prev, fPay) != "" {
		t.Error("no change, no note")
	}
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{next}
	m.enterCommandMode()
	if form := plainText(m.formView()); !strings.Contains(form, "42.52  ↑ Δ$4.43") {
		t.Errorf("the form:\n%s", form)
	}
}

func TestTheSeedHasOffersWhoseTermsChanged(t *testing.T) {
	var n int
	for _, r := range DevSeedSets(time.Now())["demo-edge-cases"] {
		if len(r.Revisions) == 2 {
			n++
			if dir, _ := termChange(r, fPay); r.Vendor == "Best Buy" && dir != 1 {
				t.Errorf("Best Buy's pay rose: %d", dir)
			}
		}
	}
	if n != 3 {
		t.Errorf("%d seeded offers changed, want 3", n)
	}
}

func TestTheLogSaysHowMuchEachChangedItemMoved(t *testing.T) {
	prev := Route{Pay: 12.56, Miles: 2, Duration: 40 * time.Minute}
	next := prev
	next.Pay, next.Miles = 12.67, 1.5
	next = Revised(prev, next, time.Now())
	if got := logDelta(next, fPay) + logDelta(next, fMiles) + logDelta(next, fDuration); got != " (Δ+$0.11) (Δ-0.5)" {
		t.Errorf("log deltas = %q", got)
	}
}
