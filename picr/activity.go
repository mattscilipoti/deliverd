// The activity log: every message the app has said (saved, looked up, closed, failed to save...),
// newest last, kept between runs in a small hidden file beside the saved sets. Form feedback ("pay
// must be a dollar amount") is not activity: it is about what is being typed and is not kept.

package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// An Entry is one message: when it was said, what, and whether it was a failure.
type Entry struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
	Bad  bool      `json:"bad,omitempty"`
}

// The log is limited so it stays quick to load: at most maxActivity entries are kept, and a file over
// maxActivityBytes is cut back to them when it is loaded.
var (
	maxActivity      = 200
	maxActivityBytes = int64(64 * 1024)
)

const activityFile = ".activity.jsonl"

func (s Store) activityPath() string { return filepath.Join(s.Dir, activityFile) }

// LoadActivity reads the saved log, oldest first. A line that does not read is skipped. A file with
// more than maxActivity entries, or over maxActivityBytes, is rewritten with only the newest.
func (s Store) LoadActivity() []Entry {
	if s.Dir == "" {
		return nil
	}
	f, err := os.Open(s.activityPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	var all []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Text != "" {
			e.At = e.At.Local()
			all = append(all, e)
		}
	}
	info, _ := f.Stat()
	if len(all) > maxActivity || info != nil && info.Size() > maxActivityBytes {
		all = all[max(len(all)-maxActivity, 0):]
		s.rewriteActivity(all)
	}
	return all
}

func (s Store) rewriteActivity(entries []Entry) {
	var b strings.Builder
	for _, e := range entries {
		e.At = e.At.UTC()
		line, _ := json.Marshal(e)
		b.Write(line)
		b.WriteByte('\n')
	}
	tmp := s.activityPath() + ".tmp"
	if os.WriteFile(tmp, []byte(b.String()), 0o644) == nil {
		os.Rename(tmp, s.activityPath())
	}
}

// AppendActivity adds one entry to the log file; a failure to write is not worth interrupting for.
func (s Store) AppendActivity(e Entry) {
	if s.Dir == "" {
		return
	}
	e.At = e.At.UTC()
	line, err := json.Marshal(e)
	if err != nil || os.MkdirAll(s.Dir, 0o755) != nil {
		return
	}
	f, err := os.OpenFile(s.activityPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(line, '\n'))
}

// logActivity records a message: kept in the log, saved, and, if the Activity tab is not the one
// showing, counted as unread with the tab blinking.
func (m *model) logActivity(text string, bad bool) {
	text = strings.TrimSpace(strings.ReplaceAll(text, InfoMark+" ", ""))
	if text == "" {
		return
	}
	e := Entry{At: m.now(), Text: text, Bad: bad}
	m.activity = append(m.activity, e)
	if over := len(m.activity) - maxActivity; over > 0 {
		m.activity = append([]Entry(nil), m.activity[over:]...)
		m.activitySeen = max(m.activitySeen-over, 0)
	}
	m.store.AppendActivity(e)
	if m.activeTab() != tabActivity {
		m.tabFlash, m.flashAsk = flashFrames, true
	}
}

// unreadActivity is how many messages have come since the Activity tab was last showing.
func (m model) unreadActivity() int { return max(len(m.activity)-m.activitySeen, 0) }
