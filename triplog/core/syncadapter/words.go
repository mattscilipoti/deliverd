package syncadapter

// Words is the sentence a Go screen (the TUI) shows for a sync status or error code (SPEC.md §12). The screen keys off the
// code, never off the module's text. The phone has its own list in SyncWords.kt, which a test keeps in step with the spec.
func Words(code string) string {
	if w, ok := words[code]; ok {
		return w
	}
	return "Sync reports \"" + code + "\"."
}

var words = map[string]string{
	"not-started":                "Sync is unavailable on this device.",
	"not-set-up":                 "Sync is not set up.",
	"needs-token":                "Sync needs this device's GitHub token.",
	"network":                    "Offline. Entries are saved here and go out when the network returns.",
	"token-rejected":             "GitHub rejected the token. It may have expired: enter a new one (`triplog sync token`).",
	"rate-limited":               "GitHub asked this device to wait. Sync resumes by itself.",
	"forbidden":                  "The token is not allowed to do that. It needs Contents: Read and write on the repository.",
	"not-found":                  "The repository was not found, or the token cannot see it.",
	"host-error":                 "GitHub had a problem. Sync will try again.",
	"read-only-token":            "The token can only read the repository. It needs Contents: Read and write.",
	"conflict":                   "Another device wrote at the same moment. Sync will try again.",
	"unexpected":                 "Sync failed. Your entries are safe on this device; this is not something you need to fix. See the details.",
	"repo-has-data":              "That repository already holds synced data. Join from a link shown on the other device instead of starting new.",
	"own-file-newer":             "This device's file was written by a newer version of the app. Update the app.",
	"own-file-damaged":           "This device's file in the repository is damaged.",
	"own-file-malformed":         "This device's file in the repository is not readable.",
	"key-mismatch":               "The key on this device does not match the other devices. The link may have been mistyped.",
	"own-file-old-key":           "This device's file in the repository was written with an older key.",
	"own-file-unchecked":         "This device's file in the repository cannot be read with this key.",
	"newer-file":                 "Another device uses a newer version of the app. Update this app to see its changes.",
	"this-device-key":            "This device's key probably differs from the other devices'. Nothing was written. Check the link.",
	"other-device-key":           "Another device's file uses a different key.",
	"keys-differ":                "The devices use different keys.",
	"damaged-file":               "Another device's file is damaged.",
	"malformed-file":             "Another device's file is not readable.",
	"rollback":                   "An older copy of a device's file was put back in the repository.",
	"syncing":                    "Syncing...",
	"ok":                         "Synced.",
	"invalid-repo":               "The repository must look like owner/name.",
	"invalid-project":            "The project name is not valid.",
	"invalid-token":              "That does not look like a GitHub token.",
	"invalid-link":               "That link cannot be used.",
	"link-replaces-connection":   "This device already syncs with another key. Joining from that link would replace it.",
	"record-unsupported":         "That recovery record is from a version this app does not know.",
	"record-invalid":             "That recovery record is damaged.",
	"record-wrong-app":           "That recovery record belongs to another app.",
	"record-replaces-connection": "This device already syncs with another key. Restoring would replace it.",
}
