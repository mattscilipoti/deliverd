// DiagnosticsActivity.kt: everything that is for finding out what the recorder is doing rather than for using it: which build is
// installed, the recorder's state line, the latest readings (label, value with its unit, how old), and the log, newest first. It was on the
// main screen; moved here so the main screen holds only what you need while driving. Read-only; refreshed once a second while open.
package obdx.logger

import android.app.Activity
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.WindowInsets
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import org.json.JSONObject

class DiagnosticsActivity : Activity() {
    private lateinit var build: TextView
    private lateinit var recorder: TextView
    private lateinit var readings: TextView
    private lateinit var log: TextView
    private val ui = Handler(Looper.getMainLooper())
    private val tick = object : Runnable { override fun run() { render(); ui.postDelayed(this, 1000) } }

    private fun dp(n: Int) = (n * resources.displayMetrics.density).toInt()
    private fun ink(): Int {
        val a = obtainStyledAttributes(intArrayOf(android.R.attr.textColorPrimary))
        try { return a.getColor(0, 0xFFFFFFFF.toInt()) } finally { a.recycle() }
    }

    private fun heading(t: String) = TextView(this).apply { text = t; textSize = 18f; setTypeface(typeface, android.graphics.Typeface.BOLD); setTextColor(ink()); setPadding(0, dp(16), 0, dp(4)); isFocusable = true }
    private fun body(mono: Boolean = true) = TextView(this).apply { textSize = 13f; setTextColor(ink()); setTextIsSelectable(true); if (mono) typeface = android.graphics.Typeface.MONOSPACE }

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        title = "Diagnostics"
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(dp(16), dp(16), dp(16), dp(16)) }
        col.setOnApplyWindowInsetsListener { v, insets ->
            val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
            v.setPadding(dp(16) + bars.left, dp(16) + bars.top, dp(16) + bars.right, dp(16) + bars.bottom)
            WindowInsets.CONSUMED
        }
        col.addView(android.widget.Button(this).apply { minHeight = dp(48); text = "← Back"; contentDescription = "Back"; isAllCaps = false; setOnClickListener { finish() } })
        col.addView(TextView(this).apply { text = "Diagnostics"; textSize = 22f; setTextColor(ink()) })
        // Which Go source this app's core was built from (core-stamp.sh): if it is not what you expect, the phone is behind the code: run check-installed.sh on the host.
        col.addView(heading("Build"))
        build = body().apply { text = "app: built ${BuildConfig.APP_BUILT}\ncore: ${mobile.Mobile.build()}\n(the core changes only when the Go code does)" }
        col.addView(build)
        col.addView(heading("Recorder"))
        recorder = body(); col.addView(recorder)
        col.addView(heading("Latest readings"))
        readings = body(); col.addView(readings)
        col.addView(heading("Log (newest first)"))
        log = body(); col.addView(log)
        setContentView(ScrollView(this).apply { addView(col) })
    }

    override fun onResume() { super.onResume(); ui.post(tick) }
    override fun onPause() { ui.removeCallbacks(tick); super.onPause() }

    private fun age(ms: Long): String {
        val s = ((System.currentTimeMillis() - ms) / 1000).coerceAtLeast(0)
        return if (s < 60) "$s s ago" else if (s < 3600) "${s / 60} min ago" else "${s / 3600} h ago"
    }

    private fun render() {
        val e = AppState.engine
        if (e == null) {
            recorder.text = AppState.error ?: "not running"
            readings.text = "none: the recorder is not running"
        } else try {
            val j = JSONObject(e.statusJSON())
            val who = AppState.carName.takeIf { it.isNotEmpty() && !AppState.simulated }
            val sb = StringBuilder("${if (AppState.simulated) "SIMULATED CAR: " else if (who != null) "$who: " else ""}${j.getString("state")}\n")
            if (AppState.vehicle.isNotEmpty()) sb.append("OBD_dialect ${mobile.Mobile.dialectLabel(AppState.vehicle)}\n${mobile.Mobile.dialectVerified(AppState.vehicle, AppState.year.toLong())}\n")
            sb.append("${j.getInt("reads")} readings stored, ${j.getInt("missed")} requests unanswered\n")
            // Volts is the adapter's own reading while listening, and the ECU's while recording. The recorder only reads the adapter's after it
            // hears bus traffic (a silent bus costs nothing), so it can be unknown.
            val volts = j.getDouble("volts")
            val label = if (j.getString("state") == "recording") "ECU volts" else "adapter volts"
            sb.append(if (volts > 0) "$label: %.1f V".format(volts) else "$label: unknown (read only while the bus is busy)")
            recorder.text = sb.toString()
            val latest = j.getJSONObject("latest")
            val rows = latest.keys().asSequence().map { latest.getJSONObject(it) }.sortedBy { it.optString("label") }.toList()
            readings.text = if (rows.isEmpty()) "none yet" else rows.joinToString("\n") { r -> "${r.optString("label")}: ${r.optString("display")}  (${age(r.optLong("at_ms"))})" }
        } catch (x: Exception) { recorder.text = "status unreadable: $x"; readings.text = "" }
        log.text = AppState.log().takeLast(150).asReversed().joinToString("\n")
    }
}
