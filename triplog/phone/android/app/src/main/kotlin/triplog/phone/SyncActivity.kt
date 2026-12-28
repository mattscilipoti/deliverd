// SyncActivity.kt: the Sync screen (☰ > Sync). Set up on the first device (repository owner/name and a GitHub token limited to it
// with Contents: Read and write), show the link for another device, join from a link (asking before one replaces this
// phone's key), the status line
// (by code, in SyncWords), save and restore a recovery record, replace this phone's file when the status allows it, and stop syncing.
// Plain views, like the main screen. The secret and the token are never shown after they are entered, except the link and the
// recovery record, which the owner asks for (they carry the key).
package triplog.phone

import android.app.Activity
import android.app.AlertDialog
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Intent
import android.graphics.Color
import android.graphics.Typeface
import android.os.Bundle
import android.text.InputType
import android.view.View
import android.view.ViewGroup
import android.view.WindowInsets
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import org.json.JSONObject
import tripphone.Tripphone
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

class SyncActivity : Activity() {
    private lateinit var col: LinearLayout
    private lateinit var statusText: TextView
    private lateinit var detailText: TextView
    private lateinit var body: LinearLayout
    private val ink = Color.parseColor("#4A4A4A")
    private val bad = Color.parseColor("#B71C1C")
    private val good = Color.parseColor("#1B5E20")
    private var formFor: String? = null // the set-up state the form below the status was built for
    private var note = ""               // a message to keep under the status until the next operation

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        Sync.start(this)
        col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(24, 24, 24, 24) }
        col.setOnApplyWindowInsetsListener { v, insets ->
            val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
            v.setPadding(24 + bars.left, 24 + bars.top, 24 + bars.right, 24 + bars.bottom)
            WindowInsets.CONSUMED
        }
        devBanner(this)?.let { col.addView(it) }
        col.addView(TextView(this).apply { text = "Sync"; textSize = 28f; setTypeface(typeface, Typeface.BOLD) })
        col.addView(TextView(this).apply {
            textSize = 14f; setTextColor(ink)
            text = "Your shifts, entries and gigs are copied, encrypted, into a private GitHub repository you own, and other devices read them from there. " +
                "This is experimental and has not been independently security-reviewed. Trip data holds places and odometer readings, so do not treat it as safe " +
                "for sensitive data. Merging is per entry: if two devices edit different fields of one entry, the later edit wins and the other is lost."
        })
        statusText = TextView(this).apply { textSize = 20f; setPadding(0, 24, 0, 4) }
        detailText = TextView(this).apply { textSize = 14f; setTextColor(ink) }
        col.addView(statusText); col.addView(detailText)
        body = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        col.addView(body)
        setContentView(ScrollView(this).apply { addView(col) })
        refresh()
    }

    // Coming back from another app (to copy a link or a token) must not empty the form; see [refresh].
    override fun onResume() {
        super.onResume()
        refresh()
        Sync.afterQueued { if (!isDestroyed) refresh() } // a round may be running: show how it ended
    }

    private fun btn(text: String, onClick: (View) -> Unit) = Button(this).apply { this.text = text; isAllCaps = false; setOnClickListener { onClick(it) } }
    private fun label(t: String) = TextView(this).apply { text = t; textSize = 16f; setPadding(0, 16, 0, 0); setTextColor(ink) }
    private fun field(hint: String, secret: Boolean = false) = EditText(this).apply {
        this.hint = hint; textSize = 18f; setSingleLine()
        inputType = InputType.TYPE_CLASS_TEXT or (if (secret) InputType.TYPE_TEXT_VARIATION_PASSWORD else InputType.TYPE_TEXT_VARIATION_URI)
    }

    /**
     * Shows the current status. The form under it is rebuilt only when the set-up state changes, so typed text stays.
     * Nothing here waits for a running round.
     */
    private fun refresh() {
        val st = Sync.status()
        val code = st.optString("code")
        val ok = code == "ok"
        statusText.text = SyncWords.of(code)
        statusText.setTextColor(if (ok) good else if (code in listOf("not-set-up", "syncing", "network", "rate-limited")) Color.BLACK else bad)
        val bits = mutableListOf<String>()
        if (st.optString("repo").isNotEmpty()) bits += "Repository ${st.getString("repo")}, project ${st.getString("project")}"
        if (st.optString("repo").isNotEmpty()) {
            bits += "Last synced: " + SyncWords.lastSyncText(st.optString("lastSync"), java.time.Instant.now())
            SyncWords.lastRoundText(st.optLong("lastRoundMillis"), st.optInt("lastRoundRequests"))?.let { bits += "Last round: $it" }
        }
        if (st.optString("retryAt").isNotEmpty()) bits += "Waiting until ${st.getString("retryAt")}"
        val names = st.optJSONArray("names"); if (names != null && names.length() > 0) bits += "Files: " + (0 until names.length()).joinToString { names.getString(it) }
        if (st.optString("detail").isNotEmpty()) bits += st.getString("detail")
        if (st.optBoolean("storageFailed")) bits += "The phone could not save the sync settings; a restart may forget them."
        if (Sync.startError != null) bits += "Why: ${Sync.startError}"
        val size = if (st.optString("repo").isNotEmpty()) Tripphone.syncSnapshotBytes() else -1L // read when this screen is shown, not with every status
        if (size >= 0 && st.optString("repo").isNotEmpty()) bits += "This phone's copy is ${size / 1024} KB and grows with every shift."
        if (note.isNotEmpty()) bits += note
        detailText.text = bits.joinToString("\n")

        val form = listOf(st.optBoolean("started"), st.optString("repo").isNotEmpty(), SyncWords.needsToken(code), st.optBoolean("canReplace")).joinToString()
        if (form == formFor) return
        formFor = form
        body.removeAllViews()
        if (!st.optBoolean("started")) return
        if (st.optString("repo").isEmpty()) { setupViews(); joinViews(); recordViews(false); return }
        body.addView(btn("Sync now") {
            note = ""
            Sync.now(this) { if (!isDestroyed) refresh() }
            statusText.text = SyncWords.of("syncing")
        })
        if (SyncWords.needsToken(code)) tokenViews()
        if (st.optBoolean("canReplace")) body.addView(btn("Replace this phone's file in the repository...") { confirmReplace() })
        body.addView(btn("Show the link for another device") { showLink() })
        recordViews(true)
        body.addView(btn("Join with a different link...") { b -> b.visibility = View.GONE; joinViews() })
        body.addView(btn("Stop syncing on this phone...") { confirmStop() })
    }

    private fun setupViews() {
        body.addView(label("First device: start sync"))
        val repo = field("Repository (owner/name)")
        val token = field("GitHub token (this repository, Contents: Read and write)", secret = true)
        body.addView(repo); body.addView(token)
        body.addView(btn("Start sync...") {
            AlertDialog.Builder(this).setTitle("Start a new sync?")
                .setMessage("This makes a new secret key for ${repo.text}. Use it only on the first device. To add this phone to a sync that already exists, cancel and join with a link from the other device.")
                .setPositiveButton("Start") { _, _ -> go({ Tripphone.syncSetup(repo.text.toString().trim(), token.text.toString().trim()) }) { token.setText("") } }
                .setNegativeButton("Cancel", null).show()
        })
    }

    private fun joinViews() {
        body.addView(label(if (Sync.status().optString("repo").isEmpty()) "Another device is already syncing: join" else "Join with a different link"))
        val link = field("Link from the other device")
        val token = field("GitHub token for this phone", secret = true)
        body.addView(link)
        body.addView(btn("Paste") {
            val clip = getSystemService(ClipboardManager::class.java).primaryClip
            if (clip != null && clip.itemCount > 0) link.setText(clip.getItemAt(0).coerceToText(this).toString().trim())
        })
        body.addView(token)
        body.addView(btn("Join") { join(link, token, false) })
    }

    /** Joins from the typed link. A link that would replace this phone's key asks first, keeping what was typed. */
    private fun join(link: EditText, token: EditText, replace: Boolean) {
        val l = link.text.toString().trim()
        val t = token.text.toString().trim()
        statusText.text = SyncWords.of("syncing"); statusText.setTextColor(Color.BLACK)
        note = ""
        Sync.run({ Tripphone.syncJoin(l, t, replace) }) { r ->
            if (isDestroyed) return@run
            if (r.optString("code") == "link-replaces-connection") {
                refresh()
                confirmJoinReplaces { join(link, token, true) }
                return@run
            }
            token.setText(""); link.setText("")
            if (r.optBoolean("ok")) formFor = null // rebuild the screen, so the join form closes
            show(r)
        }
    }

    private fun confirmJoinReplaces(replace: () -> Unit) = AlertDialog.Builder(this).setTitle("Replace this phone's sync connection?")
        .setMessage("This phone already syncs, and that link has a different repository or key. The key this phone holds now may not be saved anywhere else; without it, files written with it cannot be read. Save a recovery record first unless you are sure. After saving, tap Join again.")
        .setPositiveButton("Replace") { _, _ -> replace() }
        .setNeutralButton("Save recovery record...") { _, _ -> saveRecord() }
        .setNegativeButton("Cancel", null).show()

    private fun tokenViews() {
        body.addView(label("New GitHub token for this phone"))
        val token = field("GitHub token", secret = true)
        body.addView(token)
        body.addView(btn("Use this token") { go({ Tripphone.syncUpdateToken(token.text.toString().trim()) }) { token.setText("") } })
    }

    private fun recordViews(has: Boolean) {
        body.addView(label("Recovery record (keep it outside this phone: it holds the key)"))
        if (has) body.addView(btn("Save recovery record...") { saveRecord() })
        body.addView(btn("Restore from recovery record...") {
            startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*"), RESTORE)
        })
    }

    private fun saveRecord() = startActivityForResult(Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("application/json")
        .putExtra(Intent.EXTRA_TITLE, "triplog-recovery-record.json"), SAVE)

    /** Runs a Go operation in the background and shows its refusal (by code) or the new status. [after] clears typed secrets. */
    private fun go(op: () -> String, after: () -> Unit = {}) {
        statusText.text = SyncWords.of("syncing"); statusText.setTextColor(Color.BLACK)
        note = ""
        Sync.run(op) { r ->
            if (isDestroyed) return@run
            after()
            show(r)
        }
    }

    /** Shows how an operation ended: the refusal by its code, or the new status. */
    private fun show(r: JSONObject) {
        refresh()
        if (!r.optBoolean("ok")) {
            statusText.text = SyncWords.of(r.optString("code")); statusText.setTextColor(bad)
            if (r.optString("detail").isNotEmpty()) detailText.text = r.getString("detail")
        } else if (r.optBoolean("warnPublic")) {
            AlertDialog.Builder(this).setTitle("This repository is public")
                .setMessage("The contents are encrypted, but anyone can see the file names, sizes and when you sync. A private repository is better.").setPositiveButton("OK", null).show()
        }
    }

    private fun showLink() {
        val link = Tripphone.syncLink("triplog://sync")
        if (link.isEmpty()) return
        AlertDialog.Builder(this).setTitle("Link for another device")
            .setMessage("This link carries the key to your trip data: anyone holding it who can read the repository can decrypt it. Open it only on your own devices. It does not carry the token; each device needs its own.")
            .setPositiveButton("Copy") { _, _ ->
                getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("triplog sync link", link))
            }.setNegativeButton("Close", null).show()
    }

    private fun confirmReplace() = AlertDialog.Builder(this).setTitle("Replace this phone's file?")
        .setMessage("This phone's file in the repository cannot be read. Replacing it publishes this phone's current data over it. What the old file held is lost from the repository, but not from this phone or the other devices.")
        .setPositiveButton("Replace") { _, _ -> go({ JSONObject(Tripphone.syncReplaceOwnFile()).put("ok", true).toString() }) }
        .setNegativeButton("Cancel", null).show()

    private fun confirmStop() = AlertDialog.Builder(this).setTitle("Stop syncing on this phone?")
        .setMessage("This forgets the repository, key and token on this phone. Your trip data stays. To sync again you need the link or the recovery record.")
        .setPositiveButton("Stop") { _, _ -> go({ Tripphone.syncStop(); "{\"ok\":true}" }) }.setNegativeButton("Cancel", null).show()

    @Deprecated("startActivityForResult is simplest for two file pickers")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        val uri = data?.data ?: return
        if (resultCode != RESULT_OK) return
        when (requestCode) {
            SAVE -> Sync.run({ JSONObject().put("record", Tripphone.recoveryRecordJSON()).toString() }) { r ->
                // Off the main thread: reading the record waits for a running round.
                val rec = r.optString("record")
                if (rec.isEmpty()) return@run
                contentResolver.openOutputStream(uri, "wt")?.use { it.write(rec.toByteArray(Charsets.UTF_8)) }
                note = "Recovery record saved. Keep that file outside this phone, and treat it like a password."
                if (!isDestroyed) refresh()
            }
            RESTORE -> {
                val text = contentResolver.openInputStream(uri)?.use { String(it.readBytes(), Charsets.UTF_8) } ?: return
                val set = Sync.status().optString("repo").isNotEmpty()
                val run = { replace: Boolean -> go({ Tripphone.restoreFromRecordJSON(text, replace) }) }
                if (!set) run(false) else AlertDialog.Builder(this).setTitle("Replace this phone's sync connection?")
                    .setMessage("This phone already syncs. Restoring a recovery record with a different key replaces its connection. Only do this if this phone's key is wrong.")
                    .setPositiveButton("Replace") { _, _ -> run(true) }.setNegativeButton("Cancel", null).show()
            }
        }
    }

    companion object { private const val SAVE = 1; private const val RESTORE = 2 }
}
