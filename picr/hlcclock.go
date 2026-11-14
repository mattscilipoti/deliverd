// The hybrid logical clock that stamps gig records. Its format and rules match triplog/core/hlc.go (which
// is not imported: separate modules): 13 digits of wall-clock milliseconds, a 4-hex counter and the node id,
// "%013d-%04x-%s", so plain string comparison orders them. Each value is above every earlier one, even if
// the clock goes back or two are issued in the same millisecond. The node id (a random UUID made once) and
// the last value issued are kept in .gigs-clock.json beside the saved sets, so restarts stay monotonic.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// gigsClockFile is the clock's saved state, in the sets directory.
const gigsClockFile = ".gigs-clock.json"

type hlcClock struct {
	mu      sync.Mutex
	node    string
	wall    int64
	counter int
	path    string // where the state is saved, "" for nowhere
}

type hlcState struct {
	Node string `json:"node"`
	Last string `json:"last"`
}

// openHLCClock reads the saved clock in dir, or makes a new node id. dir "" keeps it in memory.
func openHLCClock(dir string) (*hlcClock, error) {
	c := &hlcClock{}
	if dir != "" {
		c.path = filepath.Join(dir, gigsClockFile)
		b, err := os.ReadFile(c.path)
		switch {
		case err == nil:
			var st hlcState
			if json.Unmarshal(b, &st) == nil && st.Node != "" {
				c.node = st.Node
				c.wall, c.counter, _ = parseHLC(st.Last)
			}
		case !errors.Is(err, os.ErrNotExist):
			return nil, err
		}
	}
	if c.node == "" {
		c.node = newUUID()
	}
	return c, nil
}

// parseHLC reads the wall time and counter of an HLC string.
func parseHLC(s string) (wall int64, counter int, ok bool) {
	n, err := fmt.Sscanf(s, "%13d-%04x", &wall, &counter)
	return wall, counter, err == nil && n == 2
}

// Observe moves the clock up to hlc when that is newer than anything it has issued.
func (c *hlcClock) Observe(hlc string) {
	w, n, ok := parseHLC(hlc)
	if !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if w > c.wall || w == c.wall && n > c.counter {
		c.wall, c.counter = w, n
	}
}

// Next is a new HLC for wall time t, saved before it is returned: if it cannot be saved it is not issued.
func (c *hlcClock) Next(t time.Time) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	wall, counter := c.wall, c.counter
	if ms := t.UnixMilli(); ms > wall {
		wall, counter = ms, 0
	} else {
		counter++ // same millisecond, or the clock went back: keep the last wall time
	}
	hlc := fmt.Sprintf("%013d-%04x-%s", wall, counter, c.node)
	if c.path != "" {
		b, _ := json.Marshal(hlcState{Node: c.node, Last: hlc})
		if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(c.path, b, 0o644); err != nil {
			return "", err
		}
	}
	c.wall, c.counter = wall, counter
	return hlc, nil
}
