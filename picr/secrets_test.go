// Tests for the secret files, the masked fields on the costs screen, and that a key never shows.

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

const testKey = "abcd1234efgh5678"

func TestASecretIsSavedPrivatelyAndReadBack(t *testing.T) {
	t.Setenv(eiaKeyEnv, "")
	st := Store{Dir: t.TempDir()}
	if v, from := st.SecretValue(EIAKey); v != "" || from != "" {
		t.Fatalf("a secret before any is saved: %q from %q", v, from)
	}
	if err := st.SaveSecret(EIAKey, testKey); err != nil {
		t.Fatal(err)
	}
	if v, from := st.SecretValue(EIAKey); v != testKey || from != "file" {
		t.Errorf("read back %q from %q", v, from)
	}
	info, err := os.Stat(st.secretPath(EIAKey))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %v, %v; want 0600", info.Mode().Perm(), err)
	}
	if dir, _ := os.Stat(filepath.Dir(st.secretPath(EIAKey))); dir.Mode().Perm() != 0o700 {
		t.Errorf("folder mode = %v, want 0700", dir.Mode().Perm())
	}
	if names, _ := st.List(); len(names) != 0 {
		t.Errorf("the secrets folder showed up as saved sets: %v", names)
	}
	// The environment wins over the file.
	t.Setenv(eiaKeyEnv, "fromtheenvironment")
	if v, from := st.SecretValue(EIAKey); v != "fromtheenvironment" || from != "env" {
		t.Errorf("env override: %q from %q", v, from)
	}
	t.Setenv(eiaKeyEnv, "")
	if err := st.SaveSecret(EIAKey, ""); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.SecretValue(EIAKey); v != "" {
		t.Error("the secret was not removed")
	}
	if err := st.SaveSecret(EIAKey, ""); err != nil {
		t.Errorf("removing a secret that isn't there: %v", err)
	}
}

func TestBadSecretsAreRejectedWithoutEchoingThem(t *testing.T) {
	st := Store{Dir: t.TempDir()}
	for _, bad := range []string{"short", "has a space in it", "line\nbreak12345", strings.Repeat("x", 300)} {
		err := st.SaveSecret(EIAKey, bad)
		if err == nil || strings.Contains(err.Error(), bad) {
			t.Errorf("%q: err = %v; want a refusal that doesn't repeat it", bad, err)
		}
	}
	if _, err := os.Stat(st.secretPath(EIAKey)); err == nil {
		t.Error("a rejected secret left a file")
	}
}

// eiaServer points the EIA client at a fake that accepts only wantKey, for the length of the test.
func eiaServer(t *testing.T, wantKey string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != wantKey {
			http.Error(w, "bad key", http.StatusForbidden)
			return
		}
		fmt.Fprint(w, eiaReply)
	}))
	old := eiaURL
	eiaURL = srv.URL
	t.Cleanup(func() { eiaURL = old; srv.Close() })
}

// saveCosts presses Enter through the costs screen, keeping every command it starts, and runs them.
func saveCosts(m model) model {
	var cmds []tea.Cmd
	for i := 0; i < len(m.costInputs); i++ {
		nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = nm.(model)
		cmds = append(cmds, cmd)
	}
	return run(m, tea.Batch(cmds...))
}

func costsModel(t *testing.T) model {
	t.Setenv(eiaKeyEnv, "")
	m := gasModel(t, &fakeGas{key: true})
	m.mode = modeCommand
	return typeInto(m, "g")
}

func TestSavingAKeyChecksItAndSaysSo(t *testing.T) {
	eiaServer(t, testKey)
	m := costsModel(t)
	if v := plainText(m.View()); !strings.Contains(v, "EIA key") || !strings.Contains(v, "(none)") {
		t.Errorf("no key field, or it doesn't say none is saved:\n%s", v)
	}
	m.costInputs[firstSecretField].SetValue(testKey)
	if v := plainText(m.View()); strings.Contains(v, testKey) {
		t.Fatalf("the key is on the screen as typed:\n%s", v)
	}
	var cmds []tea.Cmd
	for i := 0; i < len(m.costInputs); i++ {
		nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = nm.(model)
		cmds = append(cmds, cmd)
	}
	if m.err != nil || m.mode != modeCosts || !strings.Contains(m.status, "EIA key saved, checking it") {
		t.Fatalf("err=%v mode=%v status=%q; want it saved and being checked, on the costs screen", m.err, m.mode, m.status)
	}
	if v := plainText(m.View()); !strings.Contains(v, "Checking the key") || strings.Contains(v, testKey) {
		t.Errorf("the costs screen says it is checking, and never shows the key:\n%s", v)
	}
	if m.costInputs[firstSecretField].Value() != "" {
		t.Errorf("a saved key is cleared from the field")
	}
	m = run(m, tea.Batch(cmds...))
	if m.mode != modeCommand {
		t.Errorf("mode = %v: once the key works it goes on to the routes", m.mode)
	}
	if !strings.Contains(m.status, "EIA key works: gas $3.15/gal, PADD 1B, week of 2026-10-26") {
		t.Errorf("status = %q; want the follow-up to say the key works and what came back", m.status)
	}
	if n := len(m.activity); n == 0 || !strings.Contains(m.activity[n-1].Text, "EIA key works") {
		t.Errorf("the result is in the activity log to read later: %+v", m.activity)
	}
	if strings.Contains(m.status, testKey) {
		t.Error("the key is in the status line")
	}
	if m.settings.GasPerGal != 3.15 {
		t.Errorf("gas = %v; the price the check fetched should be used", m.settings.GasPerGal)
	}
	if v, from := m.store.SecretValue(EIAKey); v != testKey || from != "file" {
		t.Errorf("saved %q from %q", v, from)
	}
}

func TestAKeyTheServiceRejectsIsSavedButReportedAsNotWorking(t *testing.T) {
	eiaServer(t, "some-other-key")
	m := costsModel(t)
	m.costInputs[firstSecretField].SetValue(testKey)
	m = saveCosts(m)
	if m.mode != modeCosts {
		t.Errorf("mode = %v: a key that is rejected keeps you on the costs screen", m.mode)
	}
	if v := plainText(m.View()); !strings.Contains(v, "rejected the key") || !strings.Contains(v, "Enter the key again") || strings.Contains(v, testKey) {
		t.Errorf("the costs screen shows the rejection and what to do, not the key:\n%s", v)
	}
	if n := len(m.activity); n == 0 || !strings.Contains(m.activity[n-1].Text, "rejected the key") {
		t.Errorf("the rejection is in the activity log: %+v", m.activity)
	}
	if !strings.Contains(m.status, "rejected the key") || !strings.Contains(m.status, "Check it") || strings.Contains(m.status, testKey) {
		t.Errorf("status = %q; want a rejection that doesn't show the key", m.status)
	}
	if strings.Contains(m.status, "works") {
		t.Errorf("status = %q; a rejected key must not be reported as working", m.status)
	}
	if v, _ := m.store.SecretValue(EIAKey); v != testKey {
		t.Error("a rejected key should stay saved, since the check may be wrong or the key fixed later")
	}
}

func TestAKeyThatCouldNotBeCheckedSaysSoAndIsNotCalledBad(t *testing.T) {
	old := eiaURL
	t.Cleanup(func() { eiaURL = old })
	eiaURL = "http://127.0.0.1:1/" // nothing there
	m := costsModel(t)
	m.costInputs[firstSecretField].SetValue(testKey)
	m = saveCosts(m)
	if !strings.Contains(m.status, "couldn't be checked") || strings.Contains(m.status, "rejected") || strings.Contains(m.status, testKey) {
		t.Errorf("status = %q; want 'couldn't be checked', no rejection, no key", m.status)
	}
	if m.mode != modeCosts {
		t.Errorf("mode = %v: a key that could not be checked is not confirmed, so the screen stays", m.mode)
	}
	// Esc leaves; the message is already in the activity log.
	m = press(m, tea.KeyEsc)
	if m.mode != modeCommand || m.keyChecking != 0 {
		t.Errorf("Esc leaves: mode %v", m.mode)
	}
	if n := len(m.activity); n == 0 || !strings.Contains(m.activity[n-1].Text, "couldn't be checked") {
		t.Errorf("the message is in the activity log: %+v", m.activity)
	}
}

func TestAReopenedScreenKeepsTheKeyOnBlankAndRemovesItOnDash(t *testing.T) {
	eiaServer(t, testKey)
	m := costsModel(t)
	m.costInputs[firstSecretField].SetValue(testKey)
	m = saveCosts(m)
	m.mode = modeCommand
	m = typeInto(m, "g")
	if v := plainText(m.View()); strings.Contains(v, testKey) || !strings.Contains(v, "blank field keeps") {
		t.Errorf("reopened screen:\n%s", v)
	}
	m = saveCosts(m)
	if v, _ := m.store.SecretValue(EIAKey); v != testKey {
		t.Error("a blank field should keep the saved key")
	}
	m = typeInto(m, "g")
	m.costInputs[firstSecretField].SetValue("-")
	m = saveCosts(m)
	if v, _ := m.store.SecretValue(EIAKey); v != "" || !strings.Contains(m.status, "EIA key removed") || strings.Contains(m.status, "works") {
		t.Errorf("key = %q, status = %q; want it removed and no check", v, m.status)
	}
}

func TestAnEIAKeySavedOnTheScreenIsUsedAtOnce(t *testing.T) {
	t.Setenv(eiaKeyEnv, "")
	st := Store{Dir: t.TempDir()}
	e := &EIA{Lookup: func() string { v, _ := st.SecretValue(EIAKey); return v }}
	if e.HasKey() {
		t.Fatal("a key before one is saved")
	}
	if err := st.SaveSecret(EIAKey, testKey); err != nil {
		t.Fatal(err)
	}
	if !e.HasKey() {
		t.Error("the saved key was not picked up without a restart")
	}
}
