// Voice.go: turning what the speech recognizer heard into values and commands, so the rules are tested here and the
// Kotlin side only listens. Recognizers usually write numbers as digits ("2:05", "$7.50", "262,335") but sometimes as
// words ("two oh five"), so both are accepted. A failed parse returns the "no value" of its type (NaN, -1, "") and the
// screen says it did not understand: a guess is never stored.
package tripphone

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	onesWords = map[string]int{"zero": 0, "oh": 0, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7,
		"eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12, "thirteen": 13, "fourteen": 14, "fifteen": 15,
		"sixteen": 16, "seventeen": 17, "eighteen": 18, "nineteen": 19}
	tensWords = map[string]int{"twenty": 20, "thirty": 30, "forty": 40, "fourty": 40, "fifty": 50, "sixty": 60, "seventy": 70, "eighty": 80, "ninety": 90}
	nonWord   = regexp.MustCompile(`[^a-z0-9.:$ ]+`)
	digitRun  = regexp.MustCompile(`\d+`)
	number    = regexp.MustCompile(`\d+(?:\.\d+)?`)
	clockRe   = regexp.MustCompile(`(\d{1,2}):(\d{2})`)
	ampmRe    = regexp.MustCompile(`\b([ap])\.?m\.?\b`)
)

// clean lower-cases and removes punctuation (keeping . : and $, which numbers use), joining a spoken "a.m." as "am".
func clean(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer("a.m.", "am", "p.m.", "pm", "-", " ", "_", " ", ",", "", "'", "").Replace(s)
	return strings.Join(strings.Fields(nonWord.ReplaceAllString(s, " ")), " ")
}

// digitize turns number words into digits: "two oh five" is "2 0 5", "twenty five" is "25", "twelve fifteen" is "12 15".
func digitize(s string) string {
	toks := strings.Fields(s)
	var out []string
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if v, ok := tensWords[t]; ok {
			if i+1 < len(toks) {
				if o, ok := onesWords[toks[i+1]]; ok && o >= 1 && o <= 9 && toks[i+1] != "oh" {
					v += o
					i++
				}
			}
			out = append(out, strconv.Itoa(v))
		} else if v, ok := onesWords[t]; ok {
			out = append(out, strconv.Itoa(v))
		} else {
			out = append(out, t)
		}
	}
	return strings.Join(out, " ")
}

var (
	skipWords   = set("skip", "next", "okay", "ok", "good", "fine", "same", "yes", "keep", "keep it", "that's fine", "thats fine", "looks good", "correct", "right", "continue")
	saveWords   = set("save", "save it", "done", "confirm", "finished", "that's it", "thats it")
	cancelWords = set("cancel", "discard", "never mind", "nevermind", "forget it", "cancel it")
	clearWords  = set("clear", "blank", "none", "nothing", "no", "empty", "remove", "no pay", "no vendor")
)

func set(w ...string) map[string]bool {
	m := map[string]bool{}
	for _, x := range w {
		m[x] = true
	}
	return m
}

// ParseCommand says whether a whole utterance is a command: "skip" (keep what is there and go on), "clear" (blank
// this field and go on), "save" or "cancel"; "" for anything else, which is a value for the field.
func ParseCommand(text string) string {
	s := strings.NewReplacer(".", "", ":", "", "$", "").Replace(clean(text))
	switch {
	case skipWords[s]:
		return "skip"
	case saveWords[s]:
		return "save"
	case cancelWords[s]:
		return "cancel"
	case clearWords[s]:
		return "clear"
	}
	return ""
}

// skipSingles are words that mean "keep the default" when they appear in a short utterance.
var skipSingles = set("skip", "skipped", "skipping", "next", "pass", "okay", "ok", "default", "accept", "accepted", "fine", "good",
	"same", "yes", "yeah", "yep", "yup", "keep", "correct", "continue", "sure", "alright", "right", "leave", "proceed")

// ParseSkip says whether an utterance means "accept the default and go on": any of at most four words is a skip word
// ("skip it", "okay next", "use the default", "that's fine"). For fields whose real values never contain such words
// (numbers, times, lists); a vendor or a note must use ParseCommand, where only the whole utterance counts.
func ParseSkip(text string) bool {
	if ParseCommand(text) == "skip" {
		return true
	}
	ws := strings.Fields(strings.ReplaceAll(clean(text), ".", ""))
	if len(ws) == 0 || len(ws) > 4 {
		return false
	}
	for _, w := range ws {
		if skipSingles[w] {
			return true
		}
	}
	return false
}

// ParseTimeOfDay reads a spoken or dictated time as "HH:mm" (24 hour), "now" for "now", or "" if it is not a time.
// "2:05", "205", "two oh five", "five thirty pm", "noon" all work; with no am or pm the hour is taken as written.
func ParseTimeOfDay(text string) string {
	s := clean(text)
	switch {
	case strings.Contains(s, "noon"):
		return "12:00"
	case strings.Contains(s, "midnight"):
		return "00:00"
	case s == "now" || s == "right now" || s == "current":
		return "now"
	}
	pm, am := false, false
	if m := ampmRe.FindStringSubmatch(s); m != nil {
		pm, am = m[1] == "p", m[1] == "a"
		s = ampmRe.ReplaceAllString(s, " ")
	}
	s = digitize(s)
	var h, mi int
	if m := clockRe.FindStringSubmatch(s); m != nil {
		h, _ = strconv.Atoi(m[1])
		mi, _ = strconv.Atoi(m[2])
	} else {
		d := strings.Join(digitRun.FindAllString(s, -1), "")
		switch len(d) {
		case 1, 2:
			h, _ = strconv.Atoi(d)
		case 3:
			h, _ = strconv.Atoi(d[:1])
			mi, _ = strconv.Atoi(d[1:])
		case 4:
			h, _ = strconv.Atoi(d[:2])
			mi, _ = strconv.Atoi(d[2:])
		default:
			return ""
		}
	}
	if pm && h < 12 {
		h += 12
	}
	if am && h == 12 {
		h = 0
	}
	if h > 23 || mi > 59 {
		return ""
	}
	return fmt.Sprintf("%02d:%02d", h, mi)
}

// ParseOdometer reads miles from "262,335", "262335", "two six two three three five" or "262335 point 5"; NaN if there is none.
func ParseOdometer(text string) float64 {
	s := strings.ReplaceAll(clean(text), "point", ".")
	s = digitize(s)
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' || r == '.' {
			b.WriteRune(r)
		}
	}
	v, err := strconv.ParseFloat(strings.TrimSuffix(b.String(), "."), 64)
	if err != nil || v < 0 {
		return math.NaN()
	}
	return v
}

// ParseMoney reads an amount in cents from "$7.50", "7.50", "seven fifty", "twelve dollars and fifty cents",
// "fifty cents" or "12"; -1 if there is none.
func ParseMoney(text string) int64 {
	s := digitize(clean(strings.ReplaceAll(text, "$", " ")))
	nums := number.FindAllString(s, -1)
	if len(nums) == 0 {
		return -1
	}
	first, _ := strconv.ParseFloat(nums[0], 64)
	switch {
	case strings.Contains(s, "cent") && !strings.Contains(s, "dollar") && !strings.Contains(s, "buck"):
		return int64(math.Round(first))
	case len(nums) >= 2 && !strings.Contains(nums[0], ".") && len(nums[1]) == 2 && !strings.Contains(nums[1], "."):
		c, _ := strconv.Atoi(nums[1])
		return int64(first)*100 + int64(c)
	}
	return int64(math.Round(first * 100))
}

func norm(s string) string { return clean(strings.ReplaceAll(s, ".", "")) }

// MatchChoice returns the first of choices (a JSON array of strings) that the utterance names, as whole words, ignoring
// case and hyphens ("no show" names "no-show"); "" if none.
func MatchChoice(text, choices string) string {
	var cs []string
	if json.Unmarshal([]byte(choices), &cs) != nil {
		return ""
	}
	t := " " + norm(text) + " "
	for _, c := range cs {
		if strings.Contains(t, " "+norm(c)+" ") {
			return c
		}
	}
	return ""
}

// MatchVendor turns what was heard into a vendor: the known vendor with the same words ("cvs" is "CVS"), else the
// words with a capital letter each.
func (a *App) MatchVendor(text string) string {
	t := norm(text)
	if t == "" {
		return ""
	}
	var known []string
	json.Unmarshal([]byte(a.Vendors()), &known)
	for _, v := range known {
		if norm(v) == t {
			return v
		}
	}
	ws := strings.Fields(strings.TrimSpace(text))
	for i, w := range ws {
		if w == strings.ToLower(w) {
			ws[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(ws, " ")
}
