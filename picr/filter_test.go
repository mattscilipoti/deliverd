package main

import (
	"testing"
	"time"
)

// recentClock makes "now" an hour after the shared posted time for the posted filter, and puts it
// back when the test ends. A route posted at `posted` is then an hour old; stale is one posted three
// hours before that, four hours old.
func recentClock(t *testing.T) (recent, stale time.Time) {
	t.Helper()
	old := filterNow
	filterNow = func() time.Time { return posted.Add(time.Hour) }
	t.Cleanup(func() { filterNow = old })
	return posted, posted.Add(-3 * time.Hour)
}
