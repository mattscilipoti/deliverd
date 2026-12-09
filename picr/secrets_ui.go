// The secrets on the costs screen: a masked field for each, what is shown beside it, and saving
// what was typed. A saved key is never shown, so a blank field keeps it and "-" removes it.

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// secretNote says beside a secret's field what it is for and whether one is saved.
func (m model) secretNote(sec Secret) string {
	state := "none"
	switch _, from := m.store.SecretValue(sec); from {
	case "env":
		state = "env var"
	case "file":
		state = "saved"
	}
	return fmt.Sprintf("%s (%s)", sec.Used, state)
}

// secretPlaceholder is what an empty secret field says (an input's placeholder gets only its width
// less the label, about 10 cells); secretHint is the line under it for a saved key.
func (m model) secretPlaceholder(sec Secret) string {
	if _, from := m.store.SecretValue(sec); from == "file" {
		return "saved"
	}
	return "paste key"
}

func (m model) secretHint(sec Secret) string {
	if _, from := m.store.SecretValue(sec); from == "file" {
		return "a blank field keeps the saved key, - removes it"
	}
	return ""
}

// A secretChange is one secret the costs screen saved or removed.
type secretChange struct {
	sec     Secret
	value   string // "" for removed; never put in a message
	removed bool
}

func (c secretChange) message() string {
	if c.removed {
		return c.sec.Label + " removed"
	}
	return c.sec.Label + " saved, checking it…"
}

// saveSecretFields writes each secret field that has something typed in it: a value saves it, "-"
// removes it, blank leaves it alone.
func (m *model) saveSecretFields() (changes []secretChange, err error) {
	for i, sec := range Secrets {
		v := strings.TrimSpace(m.costInputs[firstSecretField+i].Value())
		switch v {
		case "":
			continue
		case "-":
			v = ""
		}
		if err := m.store.SaveSecret(sec, v); err != nil {
			return nil, fmt.Errorf("%s: %w", sec.Label, err)
		}
		changes = append(changes, secretChange{sec: sec, value: v, removed: v == ""})
	}
	return changes, nil
}

// verifyMsg is the result of checking a saved key with a real request.
type verifyMsg struct {
	sec    Secret
	detail string
	result any
	err    error
}

// verifySecrets checks each newly saved key (a removed one needs no check), so a key that does not
// work is reported at once, not at the next weekly refresh.
func (m model) verifySecrets(changes []secretChange) tea.Cmd {
	var cmds []tea.Cmd
	for _, c := range changes {
		if c.removed || c.sec.Verify == nil {
			continue
		}
		c, state := c, m.settings.HomeState
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), travelTimeout)
			defer cancel()
			detail, result, err := c.sec.Verify(ctx, c.value, state)
			return verifyMsg{sec: c.sec, detail: detail, result: result, err: err}
		})
	}
	return tea.Batch(cmds...)
}

// applyVerify says on the status line whether the key works, with what came back, and returns whether it does.
// A price it fetched is used like a weekly refresh. The key stays saved either way, since a failed check may be
// the network.
func (m *model) applyVerify(v verifyMsg) (works bool) {
	var rejected *KeyRejectedError
	switch {
	case v.err == nil:
		if p, ok := v.result.(GasPrice); ok {
			m.applyGas(gasMsg{price: p, auto: true})
		}
		m.status = info(fmt.Sprintf("%s works: %s", v.sec.Label, v.detail))
		return true
	case errors.As(v.err, &rejected):
		m.status = info(fmt.Sprintf("%s saved, but %s. Check it and enter it again.", v.sec.Label, v.err))
	default:
		m.status = info(fmt.Sprintf("%s saved, but couldn't be checked: %v", v.sec.Label, v.err))
	}
	return false
}

// countVerifiable is how many of the saved keys have a check to wait for (a removed one has none).
func countVerifiable(changes []secretChange) int {
	n := 0
	for _, c := range changes {
		if !c.removed && c.sec.Verify != nil {
			n++
		}
	}
	return n
}

// keyCheckView is what the costs screen says under the fields about a key just saved: that it is being
// checked, then what the check found. A key that works takes you on to the routes; one that does not keeps
// you here to enter it again (Esc leaves). Either way the message is also on the status line and in the
// activity log.
func (m model) keyCheckView() string {
	switch {
	case m.keyChecking > 0:
		return dimStyle.Render("Checking the key… Esc leaves; the result goes to the activity log either way.") + "\n"
	case m.keyLine != "" && m.keyFailed:
		return warnStyle.Render(m.keyLine) + "\n" + dimStyle.Render("Enter the key again and press Enter, or Esc to leave (the key stays saved).") + "\n"
	}
	return ""
}
