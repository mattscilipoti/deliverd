package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// fakePages answers each URL from a map: a body means 200, a missing URL means 404.
type fakePages struct {
	bodies map[string]string
	asked  []string
}

func (f *fakePages) Get(_ context.Context, url string) (int, []byte, error) {
	f.asked = append(f.asked, url)
	if b, ok := f.bodies[url]; ok {
		return 200, []byte(b), nil
	}
	return 404, nil, nil
}

func irsFixture(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/irs_rates_2025.html") // a trimmed copy of the real page, read 2026-11-16
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestIRSDigestReadsTheJointTable(t *testing.T) {
	fp, summary, err := irsDigest([]byte(irsFixture(t)))
	if err != nil || fp == "" {
		t.Fatalf("fp %q err %v", fp, err)
	}
	if !strings.Contains(summary, "2025 tables") || !strings.Contains(summary, "$23,851 to $96,950") {
		t.Errorf("summary %q", summary)
	}
	changed := strings.Replace(irsFixture(t), "$96,950", "$100,800", 1)
	if fp2, _, _ := irsDigest([]byte(changed)); fp2 == fp {
		t.Error("a changed bracket edge gave the same fingerprint")
	}
}

func TestIRSDigestSaysWhenThePageChangedShape(t *testing.T) {
	if _, _, err := irsDigest([]byte("<html>moved</html>")); err == nil || !strings.Contains(err.Error(), "by hand") {
		t.Errorf("err = %v", err)
	}
}

func taxModel(t *testing.T, p Pages, now time.Time) model {
	t.Helper()
	m := newModel(Store{Dir: t.TempDir()})
	m.pages = p
	m.now = func() time.Time { return now }
	return m
}

func TestTaxCheckFirstLookIsSavedThenUnchangedMarksItChecked(t *testing.T) {
	now := time.Date(2027, time.January, 2, 9, 0, 0, 0, time.UTC)
	p := &fakePages{bodies: map[string]string{irsRatesURL: irsFixture(t)}}
	m := taxModel(t, p, now)

	run := func() {
		msg := taxCmd(p, fedTaxID, now, false)().(taxMsg)
		m.applyTax(msg)
	}
	run()
	if !strings.Contains(m.status, "First look saved") || !m.checked[fedTaxID].IsZero() {
		t.Fatalf("first look: status %q checked %v", m.status, m.checked[fedTaxID])
	}
	run()
	if !strings.Contains(m.status, "Marked checked") || !m.checked[fedTaxID].Equal(now) {
		t.Errorf("second look: status %q checked %v", m.status, m.checked[fedTaxID])
	}
	if again := newModel(Store{Dir: m.store.Dir}); again.taxChecks[fedTaxID].Fingerprint == "" {
		t.Error("the fingerprint was not saved")
	}
}

func TestTaxCheckChangedPageStaysDueUntilYouMarkItChecked(t *testing.T) {
	now := time.Date(2027, time.January, 2, 9, 0, 0, 0, time.UTC)
	p := &fakePages{bodies: map[string]string{irsRatesURL: irsFixture(t)}}
	m := taxModel(t, p, now)
	m.applyTax(taxCmd(p, fedTaxID, now, false)().(taxMsg)) // baseline
	p.bodies[irsRatesURL] = strings.Replace(irsFixture(t), "2025 tax rates", "2026 tax rates", 1)
	m.applyTax(taxCmd(p, fedTaxID, now, false)().(taxMsg))
	if !strings.Contains(m.status, "changed since the last look") || !m.taxChecks[fedTaxID].Changed || !m.checked[fedTaxID].IsZero() {
		t.Fatalf("status %q check %+v checked %v", m.status, m.taxChecks[fedTaxID], m.checked[fedTaxID])
	}
	m.markChecked(firstTaxField)
	if m.taxChecks[fedTaxID].Changed || m.checked[fedTaxID].IsZero() {
		t.Errorf("Ctrl+T left it changed: %+v", m.taxChecks[fedTaxID])
	}
}

func TestMarylandCheckWatchesForNextYearsMemo(t *testing.T) {
	now := time.Date(2026, time.November, 20, 9, 0, 0, 0, time.UTC)
	p := &fakePages{bodies: map[string]string{sprintMemo(2026): "pdf bytes"}}
	fp1, s1, err := mdDigest(context.Background(), p, now)
	if err != nil || !strings.Contains(s1, "2026 withholding memo is up") || !strings.Contains(s1, "no 2027 memo yet") {
		t.Fatalf("%q %v", s1, err)
	}
	p.bodies[sprintMemo(2027)] = "new rates"
	fp2, s2, _ := mdDigest(context.Background(), p, now)
	if fp1 == fp2 || !strings.Contains(s2, "2027 withholding memo is up") {
		t.Errorf("a new memo did not change the fingerprint: %q", s2)
	}
}

func sprintMemo(y int) string { return fmt.Sprintf(mdMemoURL, y, y) }

func TestTaxItemsAreDueFromJanuaryAndRunTheirChecks(t *testing.T) {
	m := taxModel(t, &fakePages{}, time.Date(2026, time.December, 1, 9, 0, 0, 0, time.UTC))
	for _, r := range m.periodicRows() {
		if isTaxID(r.Item.ID) && r.State >= dueNow {
			t.Errorf("%s is due in December 2026: next %v", r.Item.ID, r.Next)
		}
	}
	m.now = func() time.Time { return time.Date(2027, time.January, 3, 9, 0, 0, 0, time.UTC) }
	if m.autoTax() == nil {
		t.Error("the tax items are due on January 3 and nothing starts")
	}
	if cmd, msg := m.runPeriodic(firstTaxField); cmd == nil || !strings.Contains(msg, "Fed tax") {
		t.Errorf("Ctrl+G on the federal field: %v %q", cmd, msg)
	}
}
