package main

import (
	"os"
	"testing"
	"time"
)

// TestMain turns off the missing-Posted alert: most tests build routes with no posted time and look at
// the other alerts. The tests of that alert turn it back on.
func TestMain(m *testing.M) {
	RequirePosted = false
	flashEvery = time.Millisecond // a blink's clock ticks at once in tests
	os.Exit(m.Run())
}
