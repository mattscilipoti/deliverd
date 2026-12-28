// Sync.kt: the phone's side of syncing through a private GitHub repository. It opens the Go sync with the protected
// secret store, and runs rounds on one background thread, only while the network is up, so logging never waits for
// it: an entry saved offline is published on a later round. The rounds themselves, the status codes and the
// merge are in Go (triplog/phone/sync.go); the words are in SyncWords.kt; the screen is SyncActivity.
package triplog.phone

import android.content.Context
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.Handler
import android.os.Looper
import org.json.JSONObject
import tripphone.Tripphone
import java.io.File
import java.util.concurrent.Executors

object Sync {
    private val worker = Executors.newSingleThreadExecutor()
    private val ui = Handler(Looper.getMainLooper())
    @Volatile private var started = false
    /** Why sync could not start (its protected storage could not be opened), or null. Never holds a secret. */
    @Volatile var startError: String? = null
        private set

    /** Opens the Go sync once. Cheap after the first call; no network. Call it from onCreate/onResume. */
    @Synchronized fun start(ctx: Context) {
        if (started) return
        try {
            val dir = ctx.applicationContext.filesDir
            Tripphone.syncStart(dir.absolutePath, KeystoreSecretStore(File(dir, "sync-store.bin")))
            started = true; startError = null
            status() // sets [syncing]
        } catch (e: Exception) {
            startError = e.message ?: e.javaClass.simpleName
        }
    }

    private fun online(ctx: Context): Boolean {
        val cm = ctx.getSystemService(ConnectivityManager::class.java)
        val caps = cm.getNetworkCapabilities(cm.activeNetwork ?: return false) ?: return false
        return caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET) && caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)
    }

    /** True once this phone is set up to sync (as of the last status read), so lists show who wrote each row. */
    @Volatile var syncing = false
        private set

    /** The current status without a round. */
    fun status(): JSONObject = JSONObject(Tripphone.syncStatusJSON()).also { syncing = it.optString("repo").isNotEmpty() }

    /** What ends the line of a row's JSON: who wrote it (when syncing and known), then the map pin (when it has a location). */
    fun lineEnd(row: JSONObject): String = SyncWords.lineEnd(row.optString("writer"), syncing, row.optBoolean("has_location"))

    /**
     * One round in the background, when set up and online; [done] runs on the main thread with the status ("merged" is how
     * many rows other devices changed here, so the screen redraws when it is above 0). A rate limit's wait is the Go
     * side's: it sends nothing until retryAt, so calling this often is harmless.
     */
    fun now(ctx: Context, done: (JSONObject) -> Unit = {}) {
        start(ctx)
        if (!started) return
        val app = ctx.applicationContext
        worker.execute {
            val st = if (online(app)) JSONObject(Tripphone.syncNow()) else status()
            syncing = st.optString("repo").isNotEmpty()
            ui.post { done(st) }
        }
    }

    /** Runs [done] on the main thread once the rounds and operations already queued have ended. */
    fun afterQueued(done: () -> Unit) { worker.execute { ui.post(done) } }

    /** Runs [op] (a Go call that talks to GitHub) off the main thread and hands its JSON result back on it. */
    fun run(op: () -> String, done: (JSONObject) -> Unit) {
        worker.execute { val r = try { JSONObject(op()) } catch (e: Exception) { JSONObject().put("ok", false).put("code", "unexpected").put("detail", e.message ?: "") }; ui.post { done(r) } }
    }
}
