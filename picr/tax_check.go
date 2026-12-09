// The periodic checks of the tax rules (the federal tax and the Maryland/county tax rows of the periodic
// table): once the year turns they fetch the official pages, reduce each to a fingerprint of the part that
// carries the rates, and compare it with the fingerprint of the last look. Unchanged: the item is marked
// checked by itself. Changed, or a new page: it stays due and says what to read, because a program cannot
// safely turn a changed page into new rates. The fingerprints live in .taxcheck.json beside the settings.
//
// The two pages: the IRS rates page (the married-filing-jointly table, plus the tax year its headings
// name) and the Comptroller of Maryland's "state and local withholding information" memo for this year and
// next (a new year's memo appearing is the news; the Maryland rates page itself needs a browser to read).

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const (
	fedTaxID = "fedtax"
	mdTaxID  = "mdtax"
)

// irsRatesURL is a variable so tests can point it at a fake server.
var irsRatesURL = "https://www.irs.gov/filing/federal-income-tax-rates-and-brackets"

// mdMemoURL is the Comptroller's withholding memo for a year; a variable for tests, like irsRatesURL.
var mdMemoURL = "https://www.marylandcomptroller.gov/content/dam/mdcomp/md/state-payroll/memos/%d/%d-maryland-state-and-local-withholding-information.pdf"

// isTaxID says whether a periodic item is one of the tax rule checks.
func isTaxID(id string) bool { return id == fedTaxID || id == mdTaxID }

// nextNewYear is the January 1 after the year of last: the rules for a year come out in the autumn before it.
func nextNewYear(last time.Time) time.Time {
	return time.Date(last.Year()+1, time.January, 1, 0, 0, 0, 0, last.Location())
}

// A TaxCheck is what the last look at a source found.
type TaxCheck struct {
	Fingerprint string    `json:"fingerprint"`
	At          time.Time `json:"at"`
	Summary     string    `json:"summary"`           // what the page said, in a line
	Changed     bool      `json:"changed,omitempty"` // the page differs from the one before, and you have not marked it checked since
}

// Pages gets the bytes of a web page; nil in a model turns the tax checks off, and tests give it a fake.
type Pages interface {
	Get(ctx context.Context, url string) (status int, body []byte, err error)
}

// HTTPPages is Pages over net/http. It sends nothing about you: a plain GET with a generic agent name.
type HTTPPages struct{ Client *http.Client }

func (h HTTPPages) Get(ctx context.Context, url string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", "picr-tax-check")
	c := h.Client
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	return resp.StatusCode, body, err
}

func digest(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

var (
	tagRE      = regexp.MustCompile(`(?s)<script.*?</script>|<style.*?</style>|<[^>]+>`)
	spaceRE    = regexp.MustCompile(`\s+`)
	irsYearRE  = regexp.MustCompile(`(20\d\d) tax rates for a single taxpayer`)
	irsMFJRE   = regexp.MustCompile(`Married filing jointly or qualifying surviving spouse(.*?)Married filing separately`)
	irsTwelveE = regexp.MustCompile(`12% (\$[\d,]+) (\$[\d,]+)`)
)

// irsDigest reduces the IRS rates page to a fingerprint of the tax year it shows and its married-filing-jointly
// table, and a line saying what that is.
func irsDigest(body []byte) (fp, summary string, err error) {
	text := spaceRE.ReplaceAllString(html.UnescapeString(tagRE.ReplaceAllString(string(body), " ")), " ")
	year := irsYearRE.FindStringSubmatch(text)
	table := irsMFJRE.FindStringSubmatch(text)
	if year == nil || table == nil {
		return "", "", errors.New("the IRS rates page no longer looks as expected (no joint-filer table found): check it by hand")
	}
	summary = fmt.Sprintf("IRS rates page shows the %s tables", year[1])
	if t := irsTwelveE.FindStringSubmatch(table[1]); t != nil {
		summary += fmt.Sprintf(": married filing jointly, 12%% from %s to %s", t[1], t[2])
	} else {
		summary += ": no 12% joint bracket in them"
	}
	return digest(year[1], table[1]), summary, nil
}

// mdDigest fingerprints the Comptroller's withholding memos for this year and next: which exist, and their bytes.
func mdDigest(ctx context.Context, p Pages, now time.Time) (fp, summary string, err error) {
	var parts, said []string
	for _, y := range []int{now.Year(), now.Year() + 1} {
		status, body, err := p.Get(ctx, fmt.Sprintf(mdMemoURL, y, y))
		switch {
		case err != nil:
			return "", "", err
		case status == http.StatusOK:
			parts = append(parts, fmt.Sprintf("%d:%s", y, digest(string(body))))
			said = append(said, fmt.Sprintf("the %d withholding memo is up", y))
		case status == http.StatusNotFound:
			parts = append(parts, fmt.Sprintf("%d:none", y))
			said = append(said, fmt.Sprintf("no %d memo yet", y))
		default:
			return "", "", fmt.Errorf("the Comptroller's site answered %d", status)
		}
	}
	return digest(parts...), "Comptroller of Maryland: " + strings.Join(said, ", "), nil
}

// fetchTaxCheck looks at the source of the tax item id.
func fetchTaxCheck(ctx context.Context, p Pages, id string, now time.Time) (fp, summary string, err error) {
	switch id {
	case fedTaxID:
		status, body, err := p.Get(ctx, irsRatesURL)
		if err != nil {
			return "", "", err
		}
		if status != http.StatusOK {
			return "", "", fmt.Errorf("the IRS site answered %d", status)
		}
		return irsDigest(body)
	case mdTaxID:
		return mdDigest(ctx, p, now)
	}
	return "", "", fmt.Errorf("no tax check called %q", id)
}

// taxMsg is a finished tax check.
type taxMsg struct {
	id          string
	fp, summary string
	err         error
	auto        bool // run by the startup check, so a failure is not worth interrupting for
}

func taxCmd(p Pages, id string, now time.Time, auto bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), travelTimeout)
		defer cancel()
		fp, summary, err := fetchTaxCheck(ctx, p, id, now)
		return taxMsg{id: id, fp: fp, summary: summary, err: err, auto: auto}
	}
}

// autoTax is the startup check: the tax items that are due, when there is a way to fetch them.
func (m model) autoTax() tea.Cmd {
	if m.pages == nil {
		return nil
	}
	var cmds []tea.Cmd
	for _, r := range m.periodicRows() {
		if isTaxID(r.Item.ID) && r.State >= dueNow {
			cmds = append(cmds, taxCmd(m.pages, r.Item.ID, m.now(), true))
		}
	}
	return tea.Batch(cmds...)
}

// applyTax files a finished check. A page that matches the last look marks the item checked; one that
// does not (or the first look at it) is kept as the new fingerprint and leaves the item due.
func (m *model) applyTax(msg taxMsg) {
	label := msg.id
	for _, it := range PeriodicItems {
		if it.ID == msg.id {
			label = it.Label
		}
	}
	if msg.err != nil {
		if !msg.auto {
			m.status = info(label + ": " + msg.err.Error())
		}
		return
	}
	prev, seen := m.taxChecks[msg.id]
	first := !seen || prev.Fingerprint == ""
	changed := !first && prev.Fingerprint != msg.fp
	if m.taxChecks == nil {
		m.taxChecks = map[string]TaxCheck{}
	}
	m.taxChecks[msg.id] = TaxCheck{Fingerprint: msg.fp, At: m.now(), Summary: msg.summary, Changed: changed || (!first && prev.Changed)}
	if err := m.store.SaveTaxChecks(m.taxChecks); err != nil {
		m.err = err
		return
	}
	switch {
	case first:
		m.status = info(label + ": " + msg.summary + ". First look saved; read it, then Ctrl+T")
	case m.taxChecks[msg.id].Changed:
		m.status = info(label + ": changed since the last look. " + msg.summary + ". Read it, update the rate if it moved, then Ctrl+T")
	default:
		if m.checked == nil {
			m.checked = map[string]time.Time{}
		}
		m.checked[msg.id] = m.now()
		if err := m.store.SavePeriodic(m.checked); err != nil {
			m.err = err
			return
		}
		m.status = info(label + ": unchanged since " + prev.At.Format(shortDate) + " (" + msg.summary + "). Marked checked")
	}
}

const taxCheckFile = ".taxcheck.json"

func (s Store) taxCheckPath() string { return filepath.Join(s.Dir, taxCheckFile) }

// LoadTaxChecks reads the fingerprints of the last looks; none saved is an empty map.
func (s Store) LoadTaxChecks() (map[string]TaxCheck, error) {
	out := map[string]TaxCheck{}
	if s.Dir == "" {
		return out, nil
	}
	data, err := os.ReadFile(s.taxCheckPath())
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return map[string]TaxCheck{}, fmt.Errorf("%s is not valid: %w", taxCheckFile, err)
	}
	return out, nil
}

// SaveTaxChecks writes the fingerprints whole, through a temporary file, like the settings.
func (s Store) SaveTaxChecks(checks map[string]TaxCheck) error {
	if s.Dir == "" {
		return errors.New("saving is unavailable: no config directory (use --dir)")
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(checks, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.taxCheckPath())
}
