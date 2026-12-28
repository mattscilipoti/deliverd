package triplog.phone

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class SyncWordsTest {
    @Test fun everyStatusCodeOfTheSpecHasWords() {
        // SPEC.md §12: round errors, status codes and operation errors (plus this app's not-started and invalid-link).
        val spec = listOf(
            "not-set-up", "needs-token", "network", "token-rejected", "rate-limited", "forbidden", "not-found", "host-error",
            "read-only-token", "conflict", "unexpected", "repo-has-data", "own-file-newer", "own-file-damaged", "own-file-malformed",
            "key-mismatch", "own-file-old-key", "own-file-unchecked", "newer-file", "this-device-key", "other-device-key",
            "keys-differ", "damaged-file", "malformed-file", "rollback", "syncing", "ok", "invalid-repo", "invalid-project",
            "invalid-token", "record-unsupported", "record-invalid", "record-wrong-app", "record-replaces-connection",
            "link-replaces-connection", "not-started", "invalid-link",
        )
        spec.forEach { assertTrue("no words for $it", it in SyncWords.codes) }
    }

    @Test fun anUnknownCodeStillSaysSomething() = assertEquals("Sync reports \"future-code\".", SyncWords.of("future-code"))

    @Test fun lastSyncShowsLocalTimeAndHowLongAgo() {
        val now = java.time.Instant.parse("2026-12-24T14:08:12Z")
        val utc = java.time.ZoneOffset.UTC
        assertEquals("2026-12-24 14:05:12 (3 min ago)", SyncWords.lastSyncText("2026-12-24T14:05:12Z", now, utc))
        assertEquals("2026-12-24 09:05:12 (3 min ago)", SyncWords.lastSyncText("2026-12-24T14:05:12Z", now, java.time.ZoneOffset.ofHours(-5)))
        assertEquals("2026-12-24 14:08:00 (just now)", SyncWords.lastSyncText("2026-12-24T14:08:00Z", now, utc))
        assertEquals("2026-12-24 11:08:12 (3 h ago)", SyncWords.lastSyncText("2026-12-24T11:08:12Z", now, utc))
        assertEquals("2026-12-20 14:08:12 (4 days ago)", SyncWords.lastSyncText("2026-12-20T14:08:12Z", now, utc))
        assertTrue(SyncWords.lastSyncText("2026-12-24T15:00:00Z", now, utc).contains("clock is off"))
        assertTrue(SyncWords.lastSyncText("", now, utc).startsWith("never"))
        assertEquals("garbage", SyncWords.lastSyncText("garbage", now, utc))
    }

    @Test fun lastRoundText() {
        assertEquals("6.2 s, 3 requests", SyncWords.lastRoundText(6200, 3))
        assertEquals("0.4 s, 1 request", SyncWords.lastRoundText(400, 1))
        assertEquals(null, SyncWords.lastRoundText(0, 0))
    }

    @Test fun tokenCodes() { assertTrue(SyncWords.needsToken("token-rejected")); assertFalse(SyncWords.needsToken("ok")) }

    @Test fun aLineEndsWithTheWritersIconThenTheMapPin() {
        assertEquals("  \uD83D\uDCF1 \uD83D\uDCCD", SyncWords.lineEnd("phone", true, true))
        assertEquals("  \uD83D\uDCBB", SyncWords.lineEnd("tui", true, false))
        assertEquals("  \uD83D\uDCCD", SyncWords.lineEnd("phone", false, true))
        assertEquals("", SyncWords.lineEnd("", true, false))
    }

    @Test fun writerIconNamesThePhoneOrTheTuiAndOnlyWhileSyncing() {
        assertEquals("\uD83D\uDCF1", SyncWords.writerIcon("phone", true))
        assertEquals("\uD83D\uDCBB", SyncWords.writerIcon("tui", true))
        assertEquals("", SyncWords.writerIcon("", true))
        assertEquals("", SyncWords.writerIcon("scanin", true))
        assertEquals("", SyncWords.writerIcon("phone", false))
    }

    @Test fun aFailedReadOfTheDatabaseIsAFailureNotASyncAndSaysTheEntriesAreSafe() {
        val words = SyncWords.of("unexpected")
        assertTrue(words, words.startsWith("Sync failed"))
        assertTrue(words, words.contains("safe on this phone"))
        assertFalse(words, words.contains("Synced"))
    }
}
