// HLC: hybrid logical clock timestamps stamped on every written row, so a later sync can pick the
// last writer without trusting the two devices' wall clocks to agree.

package core

import (
	"fmt"
	"sync"
	"time"
)

// Clock issues HLC strings: 13 digits of wall-clock milliseconds, a 4-hex counter and the node id,
// so plain string comparison orders them. Each call returns a value above every earlier one.
type Clock struct {
	mu      sync.Mutex
	node    string
	wall    int64
	counter int
}

// maxCounter is the largest value the 4-hex counter holds.
const maxCounter = 0xffff

// NewClock starts a clock for node. last is the newest HLC already issued (or "" for none), so the
// clock stays monotonic across restarts even if the system time moved back.
func NewClock(node, last string) *Clock {
	c := &Clock{node: node}
	if w, n, ok := parseHLC(last); ok {
		c.wall, c.counter = w, n
	}
	return c
}

// Observe moves the clock up to hlc if that is newer than anything it has issued, so the next stamp is above
// it. It is how a program learns of stamps another program wrote to the same database.
func (c *Clock) Observe(hlc string) {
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

// Next returns a new HLC for the wall time t.
func (c *Clock) Next(t time.Time) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ms := t.UnixMilli(); ms > c.wall {
		c.wall, c.counter = ms, 0
	} else if c.counter < maxCounter {
		c.counter++
	} else {
		// The 4-hex counter is full: carry into the wall time. Without this the counter
		// would print as 5 digits ("10000") and sort below "ffff".
		c.wall, c.counter = c.wall+1, 0
	}
	return fmt.Sprintf("%013d-%04x-%s", c.wall, c.counter, c.node)
}

func parseHLC(s string) (wall int64, counter int, ok bool) {
	n, err := fmt.Sscanf(s, "%13d-%04x", &wall, &counter)
	return wall, counter, err == nil && n == 2
}
