// Package synctest is a small test double of the GitHub calls reposync-go makes (verify, list with ETag, blob download, write own file), served
// over httptest, so two Runners can sync with each other in a test. The module's own fake is a test file inside it and
// cannot be imported (reported to the owner); this one is only as faithful as the calls it handles, which are the ones in
// SPEC.md §6. It is not a substitute for a round against real GitHub (the hand test on a throwaway repository).
package synctest

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

type FakeGitHub struct {
	mu      sync.Mutex
	token   string
	private bool              // GET /repos/{repo} says so; SetPrivate changes it
	files   map[string][]byte // "dir/name" -> bytes
	blobs   map[string][]byte // sha -> bytes
	writes  int               // PUTs that were accepted
	calls   []string          // every request, "METHOD path", in order
	delay   time.Duration     // how long each request waits before it is answered (SetDelay)
	srv     *httptest.Server
}

// New starts the double, accepting only the given token, and stops it when the test ends. The repository it serves is private.
func New(t *testing.T, token string) *FakeGitHub {
	t.Helper()
	f := &FakeGitHub{token: token, private: true, files: map[string][]byte{}, blobs: map[string][]byte{}}
	f.srv = httptest.NewServer(f)
	t.Cleanup(f.srv.Close)
	return f
}

// URL is the base URL to give a device (reposync Device.BaseURL).
func (f *FakeGitHub) URL() string { return f.srv.URL }

// SetDelay makes every later request wait this long before it is answered (a slow link).
func (f *FakeGitHub) SetDelay(d time.Duration) { f.mu.Lock(); f.delay = d; f.mu.Unlock() }

// SetPrivate says whether the repository reports itself private.
func (f *FakeGitHub) SetPrivate(p bool) { f.mu.Lock(); f.private = p; f.mu.Unlock() }

// Close stops the server: later calls fail as "network".
func (f *FakeGitHub) Close() { f.srv.Close() }

func blobSHA(b []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(b))
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}

// Writes counts the accepted writes.
func (f *FakeGitHub) Writes() int { f.mu.Lock(); defer f.mu.Unlock(); return f.writes }

// Calls is every request so far, "METHOD path", in order.
func (f *FakeGitHub) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// FileCount is how many snapshot files the repository holds.
func (f *FakeGitHub) FileCount() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.files) }

func (f *FakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	d := f.delay
	f.mu.Unlock()
	time.Sleep(d) // outside the lock: a slow host, not a stuck double
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		http.Error(w, `{"message":"Bad credentials"}`, 401)
		return
	}
	// /repos/{owner}/{name}[/contents/{path}|/git/blobs/{sha}]
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/repos/"), "/", 3)
	if len(parts) < 2 {
		http.NotFound(w, r)
		return
	}
	rest := ""
	if len(parts) == 3 {
		rest = parts[2]
	}
	switch {
	case rest == "" && r.Method == "GET":
		json.NewEncoder(w).Encode(map[string]any{"private": f.private, "permissions": map[string]bool{"push": true}})
	case strings.HasPrefix(rest, "git/blobs/") && r.Method == "GET":
		b, ok := f.blobs[strings.TrimPrefix(rest, "git/blobs/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		enc := base64.StdEncoding.EncodeToString(b)
		var wrapped strings.Builder
		for len(enc) > 60 { // GitHub wraps at 60 characters
			wrapped.WriteString(enc[:60] + "\n")
			enc = enc[60:]
		}
		wrapped.WriteString(enc + "\n")
		json.NewEncoder(w).Encode(map[string]any{"encoding": "base64", "content": wrapped.String()})
	case strings.HasPrefix(rest, "contents/") && r.Method == "GET":
		dir := strings.TrimPrefix(rest, "contents/")
		var names []string
		for p := range f.files {
			if strings.HasPrefix(p, dir+"/") {
				names = append(names, strings.TrimPrefix(p, dir+"/"))
			}
		}
		if len(names) == 0 {
			http.Error(w, `{"message":"Not Found"}`, 404)
			return
		}
		sort.Strings(names)
		var list []map[string]string
		h := sha256.New()
		for _, n := range names {
			sha := blobSHA(f.files[dir+"/"+n])
			list = append(list, map[string]string{"name": n, "type": "file", "sha": sha})
			h.Write([]byte(n + sha))
		}
		etag := `"` + hex.EncodeToString(h.Sum(nil))[:16] + `"`
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", etag)
		json.NewEncoder(w).Encode(list)
	case strings.HasPrefix(rest, "contents/") && r.Method == "PUT":
		path := strings.TrimPrefix(rest, "contents/")
		var body struct{ Message, Content, SHA string }
		raw, _ := io.ReadAll(r.Body)
		if json.Unmarshal(raw, &body) != nil {
			http.Error(w, "bad body", 400)
			return
		}
		b, err := base64.StdEncoding.DecodeString(body.Content)
		if err != nil {
			http.Error(w, "bad content", 400)
			return
		}
		cur, exists := f.files[path]
		if (exists && body.SHA != blobSHA(cur)) || (!exists && body.SHA != "") {
			http.Error(w, `{"message":"sha does not match"}`, 409)
			return
		}
		f.files[path] = b
		sha := blobSHA(b)
		f.blobs[sha] = b
		f.writes++
		json.NewEncoder(w).Encode(map[string]any{"content": map[string]string{"sha": sha}})
	default:
		http.NotFound(w, r)
	}
}
