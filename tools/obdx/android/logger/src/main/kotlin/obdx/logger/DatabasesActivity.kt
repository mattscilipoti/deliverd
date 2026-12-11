// DatabasesActivity.kt: every recording database folder on this phone (the app's private files, not visible to the Files app):
// which car it belongs to, how big it is, which months it holds and when it was last written, with a Delete button for each.
// The folder being recorded now cannot be deleted. Deleting asks first and cannot be undone. Reached from the ☰ menu on the
// main screen. Folders are the ones named "db" or "db-…" in filesDir; "checks" (car-check reports) is not a database.
package obdx.logger

import android.app.Activity
import android.app.AlertDialog
import android.graphics.Color
import android.os.Bundle
import android.view.ViewGroup
import android.view.WindowInsets
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import org.json.JSONArray
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

class DatabasesActivity : Activity() {
    private fun dp(n: Int) = (n * resources.displayMetrics.density).toInt() // sizes in dp, so they scale with the screen
    private lateinit var col: LinearLayout

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(dp(16), dp(16), dp(16), dp(16)) }
        col.setOnApplyWindowInsetsListener { v, insets ->
            val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
            v.setPadding(dp(16) + bars.left, dp(16) + bars.top, dp(16) + bars.right, dp(16) + bars.bottom)
            WindowInsets.CONSUMED
        }
        setContentView(ScrollView(this).apply { addView(col) })
    }

    override fun onResume() { super.onResume(); render() }

    private fun size(dir: File): Long = dir.walkTopDown().filter { it.isFile }.sumOf { it.length() }
    private fun fmtSize(n: Long) = if (n < 1_000_000) "%d KB".format(n / 1000) else "%.1f MB".format(n / 1e6)

    /** Which car a folder belongs to, in words: the garage (VIN) first, then the profile the folder name says. */
    private fun owner(folder: String): String {
        try {
            val cars = JSONArray(mobile.Mobile.garage(filesDir.path))
            for (i in 0 until cars.length()) {
                val c = cars.getJSONObject(i)
                if (c.optString("legacy_folder") == folder) return "old copy of " + c.optString("nickname").ifEmpty { c.getString("name") } + " (now in " + c.getString("folder") + "; delete it when you have checked the copy)"
                if (c.getString("folder") == folder) return c.optString("nickname").ifEmpty { c.getString("name") } + (if (c.optBoolean("manual")) " (added by hand)" else " (identified by VIN)")
            }
        } catch (e: Exception) { }
        val names = mobile.Mobile.dialects().lines().filter { it.isNotBlank() }.associate { it.substringBefore('\t') to it.substringAfter('\t') }
        return when {
            folder == "db-sim" -> "the SIMULATED car"
            folder == "db-unidentified" -> "unidentified: a run whose car Auto could not identify (older versions)"
            folder == "db" -> "the default car (" + (names[names.keys.firstOrNull() ?: ""] ?: "first profile") + ")"
            folder.startsWith("db-") -> names[folder.removePrefix("db-")] ?: "a car with no matching profile"
            else -> "unknown"
        }
    }

    private fun render() {
        col.removeAllViews()
        col.addView(Button(this).apply { minHeight = dp(48); text = "← Back"; contentDescription = "Back"; isAllCaps = false; setOnClickListener { finish() } })
        col.addView(TextView(this).apply { text = "Databases on this phone"; textSize = 20f })
        col.addView(TextView(this).apply { textSize = 13f; setPadding(dp(0), dp(4), dp(0), dp(0))
            text = "One folder per car, in the app's private storage. Deleting removes every reading in the folder for good." })
        val dirs = (filesDir.listFiles() ?: emptyArray()).filter { it.isDirectory && (it.name == "db" || it.name.startsWith("db-")) }
            .sortedByDescending { d -> d.walkTopDown().filter { it.isFile }.maxOfOrNull { it.lastModified() } ?: 0L }
        if (dirs.isEmpty()) {
            col.addView(TextView(this).apply { textSize = 15f; setPadding(dp(0), dp(24), dp(0), dp(0)); text = "No database yet." })
            return
        }
        var total = 0L
        for (d in dirs) { total += size(d); col.addView(card(d)) }
        col.addView(TextView(this).apply { textSize = 13f; setPadding(dp(0), dp(24), dp(0), dp(0)); text = "Total ${fmtSize(total)} in ${dirs.size} folder(s)." })
    }

    private fun card(d: File): LinearLayout {
        val folder = d.name
        val now = AppState.engine != null && (AppState.folder == folder || (AppState.simulated && folder == "db-sim"))
        val files = d.walkTopDown().filter { it.isFile }.toList()
        val months = files.map { it.name }.filter { it.startsWith("obdx-") && it.endsWith(".db") }.map { it.removePrefix("obdx-").removeSuffix(".db") }.sorted()
        val last = files.maxOfOrNull { it.lastModified() }
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(dp(20), dp(16), dp(20), dp(16))
            setBackgroundColor(if (now) Color.parseColor("#E8F5E9") else Color.parseColor("#F2F2F2")) }
        box.layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = dp(20) }
        box.addView(TextView(this).apply { textSize = 17f; text = owner(folder) + if (now) "   ● recording now" else "" })
        box.addView(TextView(this).apply { textSize = 13f; typeface = android.graphics.Typeface.MONOSPACE
            text = "folder $folder\nsize ${fmtSize(size(d))}\nmonths ${if (months.isEmpty()) "none" else months.joinToString(" ")}\n" +
                "last written ${last?.let { Clock.dayHm(it) } ?: "never"}" })
        box.addView(Button(this).apply { minHeight = dp(48);
            text = if (now) "Delete (stop recording first)" else "Delete…"; isAllCaps = false; isEnabled = !now
            setOnClickListener { confirm(d) }
        })
        return box
    }

    private fun confirm(d: File) {
        AlertDialog.Builder(this).setTitle("Delete ${d.name}?")
            .setMessage("${owner(d.name)}\n${fmtSize(size(d))} of readings, sessions and markers will be removed. This cannot be undone.")
            .setPositiveButton("Delete") { _, _ ->
                if (AppState.engine != null && (AppState.folder == d.name || (AppState.simulated && d.name == "db-sim"))) {
                    AppState.add("not deleting ${d.name}: it is being recorded"); return@setPositiveButton
                }
                val ok = d.deleteRecursively()
                AppState.add(if (ok) "deleted database folder ${d.name}" else "could not delete ${d.name} completely")
                render()
            }
            .setNegativeButton("Cancel", null).show()
    }
}
