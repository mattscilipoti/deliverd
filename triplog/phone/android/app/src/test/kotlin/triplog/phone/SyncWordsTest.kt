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
            "not-started", "invalid-link",
        )
        spec.forEach { assertTrue("no words for $it", it in SyncWords.codes) }
    }

    @Test fun anUnknownCodeStillSaysSomething() = assertEquals("Sync reports \"future-code\".", SyncWords.of("future-code"))

    @Test fun tokenCodes() { assertTrue(SyncWords.needsToken("token-rejected")); assertFalse(SyncWords.needsToken("ok")) }
}
