package main

import (
	"os"
	"testing"
	"time"
)

// TestMain turns off the missing-Posted alert: most tests build routes with no posted time and look at
// the other alerts. The tests of that alert turn it back on.
func TestMain(m *testing.M) {
	DefaultTab = tabAlerts       // and for the Alerts tab shown at start; the real default is ProductionTab (analysis_tab_test.go)
	DefaultSort = SortNetPerHour // most tests were written for the net $/hr ranking; the real default is ProductionSort (route_test.go)
	RequirePosted = false
	Clock24 = false               // most tests were written against 3:45pm; the tests of the 24-hour clock turn it on
	flashEvery = time.Millisecond // a blink's clock ticks at once in tests
	os.Exit(m.Run())
}
