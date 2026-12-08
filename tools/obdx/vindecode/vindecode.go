// Package vindecode names a car's make, model and year from part of its VIN, using NHTSA's free vPIC decoder
// (https://vpic.nhtsa.dot.gov/api/). Only the part of the VIN that names the MODEL is ever sent: positions 1-8 (maker,
// model, body, engine) and position 10 (model year). Position 9 (check digit), 11 (plant) and 12-17 (serial number) are
// what tell one car from another, so they are replaced by "*", which vPIC accepts as a wildcard. What leaves the machine is
// therefore the same for every car of that model and year and says nothing about the individual car.
//
// The package does not choose how the request is made: Pattern builds what to ask, Parse reads the answer, and Lookup does
// both over a given http.Client (for the laptop tools). The phone makes the request itself with Android's own networking
// and passes the reply to Parse (mobile.SaveDecoded). A lookup never picks a recording profile: it only names the car.
package vindecode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode"
)

// BaseURL is the vPIC decoder for a VIN (or a VIN with * wildcards), JSON.
const BaseURL = "https://vpic.nhtsa.dot.gov/api/vehicles/DecodeVinValues/"

// Info is what vPIC says about the model.
type Info struct {
	Make   string `json:"make"`
	Model  string `json:"model"`
	Year   int    `json:"year"`
	Trim   string `json:"trim,omitempty"`
	Body   string `json:"body,omitempty"`
	Engine string `json:"engine,omitempty"` // for example "1.8 L gasoline"
}

// Name is the car as a person would say it: "2014 Hyundai Elantra".
func (i Info) Name() string {
	n := strings.TrimSpace(strings.Join([]string{yearText(i.Year), i.Make, i.Model}, " "))
	return strings.Join(strings.Fields(n), " ")
}

func yearText(y int) string {
	if y == 0 {
		return ""
	}
	return strconv.Itoa(y)
}

// Pattern is the VIN with everything that identifies the individual car replaced by "*": positions 1-8 and 10 are kept.
func Pattern(vin string) (string, error) {
	vin = strings.ToUpper(strings.TrimSpace(vin))
	if len(vin) != 17 {
		return "", fmt.Errorf("vindecode: a VIN has 17 characters, not %d", len(vin))
	}
	for _, r := range vin {
		if !(unicode.IsDigit(r) || (r >= 'A' && r <= 'Z')) || r == 'I' || r == 'O' || r == 'Q' {
			return "", errors.New("vindecode: not a valid VIN (letters I, O and Q are never used)")
		}
	}
	b := []byte(vin)
	for _, p := range []int{9, 11, 12, 13, 14, 15, 16, 17} { // 1-based positions that are not model facts
		b[p-1] = '*'
	}
	return string(b), nil
}

// URL is the request for vin: only the Pattern is in it.
func URL(vin string) (string, error) {
	p, err := Pattern(vin)
	if err != nil {
		return "", err
	}
	return BaseURL + p + "?format=json", nil
}

type reply struct {
	Results []map[string]string `json:"Results"`
}

// Parse reads vPIC's JSON reply. It is an error when the make and model are both empty (the decoder did not know the car).
func Parse(body []byte) (Info, error) {
	var r reply
	if err := json.Unmarshal(body, &r); err != nil {
		return Info{}, fmt.Errorf("vindecode: not a vPIC reply: %w", err)
	}
	if len(r.Results) == 0 {
		return Info{}, errors.New("vindecode: the reply has no result")
	}
	m := r.Results[0]
	i := Info{Make: nice(m["Make"]), Model: strings.TrimSpace(m["Model"]), Trim: strings.TrimSpace(m["Trim"]), Body: strings.TrimSpace(m["BodyClass"])}
	i.Year, _ = strconv.Atoi(strings.TrimSpace(m["ModelYear"]))
	eng := strings.TrimSpace(m["DisplacementL"])
	if eng != "" {
		if f, err := strconv.ParseFloat(eng, 64); err == nil {
			eng = strconv.FormatFloat(f, 'f', 1, 64)
		}
		eng += " L"
		if fuel := strings.ToLower(strings.TrimSpace(m["FuelTypePrimary"])); fuel != "" {
			eng += " " + fuel
		}
	}
	i.Engine = eng
	if i.Make == "" && i.Model == "" {
		return Info{}, errors.New("vindecode: the decoder did not recognise this car")
	}
	return i, nil
}

// nice turns "HYUNDAI" into "Hyundai"; a short all-capital make (BMW, GMC) is left as it is.
func nice(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 3 || s != strings.ToUpper(s) {
		return s
	}
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// Lookup asks the decoder at base (BaseURL, or a test server) about vin. c may be nil (http.DefaultClient).
func Lookup(ctx context.Context, c *http.Client, base, vin string) (Info, error) {
	p, err := Pattern(vin)
	if err != nil {
		return Info{}, err
	}
	if c == nil {
		c = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+p+"?format=json", nil)
	if err != nil {
		return Info{}, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return Info{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Info{}, fmt.Errorf("vindecode: the decoder answered %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Info{}, err
	}
	return Parse(b)
}
