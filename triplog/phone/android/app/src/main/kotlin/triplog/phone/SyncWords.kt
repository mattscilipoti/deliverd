// SyncWords.kt: the words the screen shows for a sync status code (SPEC.md §12). The screen keys off the code, never off
// Go's text; this is the only place the wording lives. Pure Kotlin, so a plain unit test covers it.
package triplog.phone

object SyncWords {
    /** Every code the Go side can report, with its sentence. Add a code here when the spec adds one; a test checks the list. */
    val codes: Map<String, String> = mapOf(
        "not-started" to "Sync is unavailable: its protected storage could not be opened. Logging is not affected.",
        "not-set-up" to "Sync is not set up.",
        "needs-token" to "Sync needs this device's GitHub token.",
        "network" to "Offline. Entries are saved here and go out when the network returns.",
        "token-rejected" to "GitHub rejected the token. It may have expired: enter a new one.",
        "rate-limited" to "GitHub asked this phone to wait. Sync resumes by itself.",
        "forbidden" to "The token is not allowed to do that. It needs Contents: Read and write on the repository.",
        "not-found" to "The repository was not found, or the token cannot see it.",
        "host-error" to "GitHub had a problem. Sync will try again.",
        "read-only-token" to "The token can only read the repository. It needs Contents: Read and write.",
        "conflict" to "Another device wrote at the same moment. Sync will try again.",
        "unexpected" to "Sync failed. Your entries are safe on this phone; this is not something you need to fix. See the details below.",
        "repo-has-data" to "That repository already holds synced data. Join from a link shown on the other device instead of starting new.",
        "own-file-newer" to "This phone's file was written by a newer version of the app. Update the app.",
        "own-file-damaged" to "This phone's file in the repository is damaged.",
        "own-file-malformed" to "This phone's file in the repository is not readable.",
        "key-mismatch" to "The key on this phone does not match the other devices. The link may have been mistyped.",
        "own-file-old-key" to "This phone's file in the repository was written with an older key.",
        "own-file-unchecked" to "This phone's file in the repository cannot be read with this key.",
        "newer-file" to "Another device uses a newer version of the app. Update this app to see its changes.",
        "this-device-key" to "This phone's key probably differs from the other devices'. Nothing was written. Check the link.",
        "other-device-key" to "Another device's file uses a different key.",
        "keys-differ" to "The devices use different keys.",
        "damaged-file" to "Another device's file is damaged.",
        "malformed-file" to "Another device's file is not readable.",
        "rollback" to "An older copy of a device's file was put back in the repository.",
        "syncing" to "Syncing...",
        "ok" to "Synced.",
        "invalid-repo" to "The repository must look like owner/name.",
        "invalid-project" to "The project name is not valid.",
        "invalid-token" to "That does not look like a GitHub token.",
        "invalid-link" to "That link cannot be used.",
        "link-replaces-connection" to "This phone already syncs with another key. Joining from that link would replace it.",
        "record-unsupported" to "That recovery record is from a version this app does not know.",
        "record-invalid" to "That recovery record is damaged.",
        "record-wrong-app" to "That recovery record belongs to another app.",
        "record-replaces-connection" to "This phone already syncs with another key. Restoring would replace it.",
    )

    /**
     * The icon for the program that wrote a row last ("phone", "tui"), or "" when the row's writer is not known or when
     * [syncing] is false (without sync every row is this phone's, so an icon would say nothing).
     */
    fun writerIcon(kind: String, syncing: Boolean): String = if (!syncing) "" else when (kind) {
        "phone" -> "\uD83D\uDCF1"
        "tui" -> "\uD83D\uDCBB"
        else -> ""
    }

    /** What ends a row's line: the writer's icon, then the map pin when the row has a location. */
    fun lineEnd(kind: String, syncing: Boolean, hasLocation: Boolean): String {
        val marks = listOf(writerIcon(kind, syncing), if (hasLocation) "\uD83D\uDCCD" else "").filter { it.isNotEmpty() }
        return if (marks.isEmpty()) "" else "  " + marks.joinToString(" ")
    }

    fun of(code: String): String = codes[code] ?: "Sync reports \"$code\"."

    /**
     * "never", or the local date and time of the last good round with how long ago it was: "2026-12-24 14:05 (3 min ago)".
     * [iso] is the RFC 3339 time from the status ("" when none). Pure, so a unit test covers it.
     */
    fun lastSyncText(iso: String, now: java.time.Instant, zone: java.time.ZoneId = java.time.ZoneId.systemDefault()): String {
        if (iso.isEmpty()) return "never (since this phone was set up)"
        val at = try { java.time.Instant.parse(iso) } catch (e: Exception) { return iso }
        val when_ = java.time.format.DateTimeFormatter.ofPattern("yyyy-MM-dd HH:mm:ss").withZone(zone).format(at)
        val secs = java.time.Duration.between(at, now).seconds
        val ago = when {
            secs < 0 -> "in the future: this phone's clock is off"
            secs < 60 -> "just now"
            secs < 3600 -> "${secs / 60} min ago"
            secs < 86400 -> "${secs / 3600} h ago"
            else -> "${secs / 86400} days ago"
        }
        return "$when_ ($ago)"
    }

    /** "6.2 s, 3 requests", or null before any round in this run. */
    fun lastRoundText(millis: Long, requests: Int): String? =
        if (requests <= 0) null else "%.1f s, %d request%s".format(java.util.Locale.US, millis / 1000.0, requests, if (requests == 1) "" else "s")

    /** Codes after which a new token is the next step. */
    fun needsToken(code: String) = code == "needs-token" || code == "token-rejected"
}
