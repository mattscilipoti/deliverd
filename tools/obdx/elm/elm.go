// Package elm holds what the programs share about ELM327 text: reassembling
// ISO-TP replies and the rule for which requests are ever sent.
package elm

import (
	"fmt"
	"regexp"
	"strings"
)

var hexByte = regexp.MustCompile(`^[0-9A-Fa-f]{2}$`)

// Assemble reassembles ISO-TP replies per responding ID from ELM327 text with
// headers on (ATH1): single frames (0n), first frames (10 ll), consecutive (2n).
// A reply that holds fewer bytes than its frame declares is dropped, never
// returned partly: a single frame shorter than its length, or a multi-frame
// reply that ends before its declared length.
func Assemble(text string) map[string][]int {
	out := map[string][]int{}
	want := map[string]int{} // declared length from a first frame
	defer func() {           // drop the padding in the last consecutive frame
		for id, n := range want {
			switch {
			case len(out[id]) > n:
				out[id] = out[id][:n]
			case len(out[id]) < n:
				delete(out, id)
			}
		}
	}()
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		for len(f) > 0 {
			// A line can hold several frames when the adapter joins them: split at each 3-digit ID.
			if len(f[0]) != 3 {
				break
			}
			id, rest := f[0], f[1:]
			end := len(rest)
			for i, t := range rest {
				if len(t) == 3 {
					end = i
					break
				}
			}
			var b []int
			for _, t := range rest[:end] {
				if !hexByte.MatchString(t) {
					break
				}
				var n int
				fmt.Sscanf(t, "%x", &n)
				b = append(b, n)
			}
			if len(b) > 0 {
				switch b[0] >> 4 {
				case 0:
					if n := b[0] & 0xF; n <= len(b)-1 {
						out[id] = append(out[id], b[1:1+n]...)
					}
				case 1:
					if len(b) > 2 {
						want[id] = (b[0]&0xF)<<8 | b[1]
						out[id] = append(out[id], b[2:]...)
					}
				case 2:
					out[id] = append(out[id], b[1:]...)
				}
			}
			f = rest[end:]
		}
	}
	return out
}

// ReadOnly reports whether a request uses only services 01 or 21 (data reads).
func ReadOnly(req string) bool {
	return len(req) >= 4 && (strings.HasPrefix(req, "01") || strings.HasPrefix(req, "21"))
}
