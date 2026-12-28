// OBD boost: while a session is open, triplog asks the obdx recorder (over its control socket) to read the
// odometer more often, so the odometer prompts can be answered from the recorder's database at once.
// The request carries a time to live, so if triplog goes away the recorder returns to its normal rate
// by itself; triplog renews it while the session is open and cancels it when the session ends.

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const (
	boostEvery = 90 * time.Second // how often the recorder reads the odometer while boosted
	boostTTL   = 30 * time.Minute // the boost ends by itself this long after the last request
	boostRenew = 10 * time.Minute // triplog asks again this often while the session is open
)

// OdoBoost turns the faster odometer reading on or off. The recorder may not be running: that is an error
// nobody needs to see, since the odometer is then read live.
type OdoBoost func(on bool) error

// SocketBoost talks to the recorder's control socket (<dir>/obdx.sock, one JSON line each way).
func SocketBoost(dir string) OdoBoost {
	return func(on bool) error {
		c, err := net.DialTimeout("unix", filepath.Join(dir, "obdx.sock"), 2*time.Second)
		if err != nil {
			return err
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(5 * time.Second))
		req := map[string]any{"op": "odo-normal"}
		if on {
			req = map[string]any{"op": "odo-fast", "ms": boostEvery.Milliseconds(), "ttl_s": int(boostTTL.Seconds())}
		}
		if err := json.NewEncoder(c).Encode(req); err != nil {
			return err
		}
		line, err := bufio.NewReader(c).ReadBytes('\n')
		if err != nil {
			return err
		}
		var rp struct {
			OK  bool   `json:"ok"`
			Err string `json:"err"`
		}
		if err := json.Unmarshal(line, &rp); err != nil {
			return err
		}
		if !rp.OK {
			return errors.New(rp.Err)
		}
		return nil
	}
}

// syncBoost makes the recorder's rate match the session: boosted and renewed while one is open, normal
// when there is none. It returns the background request to send, if any.
func (m *model) syncBoost() tea.Cmd {
	if m.boost == nil {
		return nil
	}
	send := m.boost
	open := m.session != nil && !m.reviewing() || m.reviewing() && m.openBehind // a finished session on screen is not one in progress
	switch now := m.now(); {
	case open && (!m.boosted || now.Sub(m.boostAt) >= boostRenew):
		m.boosted, m.boostAt = true, now
		return func() tea.Msg { send(true); return nil }
	case !open && m.boosted:
		m.boosted = false
		return func() tea.Msg { send(false); return nil }
	}
	return nil
}
