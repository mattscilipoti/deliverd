// Weekly US retail gas prices from the U.S. Energy Information Administration's open data API
// (needs a free key: saved on the costs screen, or in EIA_API_KEY): the client, the state-to-region map, and the TUI wiring that
// fills the gas price setting at startup (weekly) and on the p key.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// The API terms ask that the source be named "EIA" or "U.S. Energy Information Administration",
// that the names not imply EIA endorses picr, and that the EIA logo not be used without permission.
// So picr shows the name wherever the price is shown, and never the logo.
const eiaCredit = "U.S. Energy Information Administration (EIA)"

// eiaURL is a variable so tests can point it at a fake server.
var eiaURL = "https://api.eia.gov/v2/petroleum/pri/gnd/data/"

const (
	eiaKeyEnv  = "EIA_API_KEY"
	eiaSignup  = "https://www.eia.gov/opendata/register.php"
	gasRefresh = 7 * 24 * time.Hour // EIA publishes weekly, on Mondays
)

// GasPrice is one weekly price for regular gasoline.
type GasPrice struct {
	Dollars float64 // per gallon, regular
	Premium float64 // per gallon, premium: 0 when the answer had none
	Area    string  // "Central Atlantic (PADD 1B)"
	Period  string  // the Monday the price is for, "2026-10-26"
}

// GasPrices looks up the latest regular gas price for a home state.
type GasPrices interface {
	HasKey() bool
	Fetch(ctx context.Context, state string) (GasPrice, error)
}

// KeyRejectedError says the service refused the key itself (HTTP 401 or 403), as opposed to a
// network failure or a busy server.
type KeyRejectedError struct{ Host string }

func (e *KeyRejectedError) Error() string { return e.Host + " rejected the key" }

// EIA is GasPrices over the EIA API.
type EIA struct {
	Client *http.Client
	URL    string
	Key    string // a fixed key (tests); otherwise Lookup is asked each time, so a key saved on the costs screen is used at once
	Lookup func() string
}

func NewEIA() *EIA {
	return &EIA{Client: &http.Client{Timeout: 15 * time.Second}, URL: eiaURL}
}

// key is the API key now: the fixed one, or the saved or environment one.
func (e *EIA) key() string {
	if e.Key != "" || e.Lookup == nil {
		return e.Key
	}
	return e.Lookup()
}

func (e *EIA) HasKey() bool { return e.key() != "" }

// eiaArea is the EIA region whose price stands for a state. EIA publishes weekly prices for the
// US, for its five PADD regions (the East Coast is split in three) and for a few states and cities.
func eiaArea(state string) string {
	for area, states := range map[string]string{
		"R1X": "CT ME MA NH RI VT",
		"R1Y": "DE DC MD NJ NY PA",
		"R1Z": "FL GA NC SC VA WV",
		"R20": "IA IL IN KS KY MI MN MO ND NE OH OK SD TN WI",
		"R30": "AL AR LA MS NM TX",
		"R40": "CO ID MT UT WY",
		"R50": "AK AZ CA HI NV OR WA",
	} {
		for _, s := range strings.Fields(states) {
			if s == state {
				return area
			}
		}
	}
	return "NUS" // the national average
}

// scrub keeps the API key out of an error: Go's HTTP errors print the whole URL.
func (e *EIA) scrub(err error) error {
	if k := e.key(); err != nil && k != "" {
		return errors.New(strings.ReplaceAll(err.Error(), k, "***"))
	}
	return err
}

// Fetch is the latest weekly price of regular gasoline for the state's region.
func (e *EIA) Fetch(ctx context.Context, state string) (GasPrice, error) {
	if !e.HasKey() {
		return GasPrice{}, fmt.Errorf("no EIA key: register free at %s, then enter it on the costs screen (g) or set %s", eiaSignup, eiaKeyEnv)
	}
	area := eiaArea(state)
	for _, a := range []string{area, "NUS"} {
		p, err := e.fetchArea(ctx, a)
		var rejected *KeyRejectedError
		if err == nil || a == "NUS" || errors.As(err, &rejected) {
			return p, err
		}
	}
	return GasPrice{}, errors.New("unreachable")
}

func (e *EIA) fetchArea(ctx context.Context, area string) (GasPrice, error) {
	q := url.Values{
		"api_key": {e.key()}, "frequency": {"weekly"}, "data[0]": {"value"},
		"facets[duoarea][]": {area}, "sort[0][column]": {"period"}, "sort[0][direction]": {"desc"},
		"length": {"40"}, // the newest week or two of every grade and fuel for the area
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.URL+"?"+q.Encode(), nil)
	if err != nil {
		return GasPrice{}, e.scrub(err)
	}
	req.Header.Set("User-Agent", geoUserAgent)
	resp, err := e.Client.Do(req)
	if err != nil {
		return GasPrice{}, e.scrub(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return GasPrice{}, &KeyRejectedError{Host: req.URL.Host}
	}
	if resp.StatusCode != http.StatusOK {
		return GasPrice{}, fmt.Errorf("EIA answered %s", resp.Status)
	}
	var body struct {
		Response struct {
			Data []struct {
				Period      string          `json:"period"`
				AreaName    string          `json:"area-name"`
				Product     string          `json:"product"`
				ProductName string          `json:"product-name"`
				Value       json.RawMessage `json:"value"`
			} `json:"data"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return GasPrice{}, e.scrub(err)
	}
	// Regular gasoline is product EPMR, premium EPMP, though sources disagree on the codes, so the names count too. The rows are
	// newest first: the regular price of the newest week, and the premium price of that same week.
	var out GasPrice
	for _, r := range body.Response.Data {
		isRegular := r.Product == "EPMR" || strings.EqualFold(strings.TrimSpace(r.ProductName), "Regular Gasoline")
		isPremium := r.Product == "EPMP" || strings.EqualFold(strings.TrimSpace(r.ProductName), "Premium Gasoline")
		if !isRegular && !isPremium {
			continue
		}
		v, err := strconv.ParseFloat(strings.Trim(string(r.Value), `"`), 64)
		if err != nil || math.IsNaN(v) || v < 0.5 || v > 20 {
			continue
		}
		v = math.Round(v*100) / 100
		switch {
		case isRegular && out.Dollars == 0:
			out = GasPrice{Dollars: v, Premium: out.Premium, Area: titleArea(r.AreaName), Period: r.Period}
		case isPremium && out.Premium == 0 && (out.Period == "" || out.Period == r.Period):
			out.Premium = v
		}
		if out.Dollars > 0 && out.Premium > 0 {
			break
		}
	}
	if out.Dollars == 0 {
		return GasPrice{}, fmt.Errorf("EIA had no regular gasoline price for %s", area)
	}
	if out.Premium > 0 && out.Premium < out.Dollars { // not a real answer
		out.Premium = 0
	}
	return out, nil
}

// titleArea turns EIA's "PADD 1B" or "CENTRAL ATLANTIC (PADD 1B)" into "PADD 1B" or "Central Atlantic (PADD 1B)".
func titleArea(s string) string {
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		if strings.HasPrefix(w, "(") || w == "padd" || strings.ContainsAny(w, "0123456789.") || len(w) <= 2 {
			words[i] = strings.ToUpper(w)
			continue
		}
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// gasMsg is a finished price lookup; auto is true for the weekly one at startup.
type gasMsg struct {
	price GasPrice
	err   error
	auto  bool
}

func fetchGas(g GasPrices, state string, auto bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), travelTimeout)
		defer cancel()
		p, err := g.Fetch(ctx, state)
		return gasMsg{price: p, err: err, auto: auto}
	}
}

// autoGas is the weekly refresh at startup: only with a key, // refreshed even when you typed your own price (that only updates the comparison), and only when the last one is over a week old.
func (m model) autoGas() tea.Cmd {
	if m.gas == nil || !m.gas.HasKey() {
		return nil
	}
	if !m.settings.GasFetched.IsZero() && m.now().Sub(m.settings.GasFetched) < gasRefresh {
		return nil
	}
	return fetchGas(m.gas, m.settings.HomeState, true)
}

// applyGas files a finished price into the settings and saves them. The price is always kept as
// the reference; it becomes the gas price too unless the weekly refresh finds you've typed your own.
func (m *model) applyGas(msg gasMsg) {
	if msg.err != nil {
		if !msg.auto { // a failed weekly refresh is not worth interrupting for
			m.status = info("Gas price: " + msg.err.Error())
		}
		return
	}
	s := &m.settings
	s.GasRef = msg.price.Dollars
	if msg.price.Premium > 0 {
		s.PremiumSpread = math.Round((msg.price.Premium-msg.price.Dollars)*100) / 100
	}
	s.GasSource = fmt.Sprintf("EIA %s, week of %s", msg.price.Area, msg.price.Period)
	s.GasFetched = m.now()
	switch {
	case msg.auto && s.GasManual:
		// keep your price; the comparison on the costs screen is what changed
	default:
		s.GasPerGal, s.GasManual = msg.price.Dollars, false
		m.status = info(fmt.Sprintf("Gas $%.2f/gal: %s", msg.price.Dollars, s.GasSource))
	}
	if err := m.store.SaveSettings(m.settings); err != nil {
		m.err = fmt.Errorf("couldn't save the gas price: %w", err)
	}
	m.fillCosts(m.settings)
}
