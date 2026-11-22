// The action names settled on 2026-11-22: "deliver" became "delivery" and "offer" became "accepted" (Accepted Bid: the
// driver bids on a gig and logs only the acceptance, which starts the drive to the pickup). Drafts and references
// written before then still say the old names, so every place that reads one renames them first.

package main

var oldActionNames = map[string]string{"deliver": "delivery", "offer": "accepted"}

// renameActions rewrites an old action name to its new one, anywhere a draft keeps an "action" value (the rows and the
// reader's first reading of them).
func renameActions(v any) {
	switch x := v.(type) {
	case obj:
		for k, val := range x {
			if s, ok := val.(string); ok && k == "action" {
				if n, old := oldActionNames[s]; old {
					x[k] = n
				}
				continue
			}
			renameActions(val)
		}
	case []any:
		for _, e := range x {
			renameActions(e)
		}
	}
}
