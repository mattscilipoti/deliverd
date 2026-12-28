// The stand-in for GitHub in these tests: the module's fake (reposynctest), plus the two things it cannot do that
// these tests need, a slow link and a repository that is public.

package syncadapter

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/mattscilipoti/local-first-repo-sync/reposync-go/reposynctest"
)

type testHost struct {
	*reposynctest.FakeGitHub
	mu     sync.Mutex // the fake is for one goroutine
	delay  time.Duration
	public bool
	writes int
}

func newHost() *testHost {
	h := &testHost{FakeGitHub: reposynctest.New(testRepo)}
	h.Token = testToken
	return h
}

// SetDelay makes every later request wait this long before it is answered.
func (h *testHost) SetDelay(d time.Duration) { h.mu.Lock(); h.delay = d; h.mu.Unlock() }

// Writes counts the accepted writes.
func (h *testHost) Writes() int { h.mu.Lock(); defer h.mu.Unlock(); return h.writes }

// FileCount is how many snapshot files the repository holds.
func (h *testHost) FileCount() int { return len(h.Names("triplog/devices")) }

func (h *testHost) RoundTrip(r *http.Request) (*http.Response, error) {
	h.mu.Lock()
	delay := h.delay
	h.mu.Unlock()
	time.Sleep(delay)
	h.mu.Lock()
	defer h.mu.Unlock()
	res, err := h.FakeGitHub.RoundTrip(r)
	switch {
	case err != nil:
	case r.Method == http.MethodPut && res.StatusCode/100 == 2:
		h.writes++
	case h.public && r.URL.Path == "/repos/"+testRepo && res.StatusCode == http.StatusOK:
		res.Body = io.NopCloser(strings.NewReader(`{"private":false,"permissions":{"push":true}}`))
	}
	return res, err
}
