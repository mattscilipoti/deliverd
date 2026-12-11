// AutoLogActivity.kt: shows autostart.log (AutoLog) on the phone, newest first: the adapter appearing and leaving, each VIN try, a hold-off
// and why, Start and Stop, the settings move. It is the file `./pull-phone-log.sh` copies to the laptop; this is for reading it in the car
// or at a stop without a cable. Times are local and Z, as in the file. Read-only; refreshed once a second while open; the text can be selected.
package obdx.logger

import android.app.Activity
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.WindowInsets
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView

class AutoLogActivity : Activity() {
    private lateinit var lines: TextView
    private lateinit var note: TextView
    private val ui = Handler(Looper.getMainLooper())
    private val tick = object : Runnable { override fun run() { render(); ui.postDelayed(this, 1000) } }

    private fun dp(n: Int) = (n * resources.displayMetrics.density).toInt()
    private fun ink(): Int {
        val a = obtainStyledAttributes(intArrayOf(android.R.attr.textColorPrimary))
        try { return a.getColor(0, 0xFFFFFFFF.toInt()) } finally { a.recycle() }
    }

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        title = "Auto start log"
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(dp(16), dp(16), dp(16), dp(16)) }
        col.setOnApplyWindowInsetsListener { v, insets ->
            val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
            v.setPadding(dp(16) + bars.left, dp(16) + bars.top, dp(16) + bars.right, dp(16) + bars.bottom)
            WindowInsets.CONSUMED
        }
        col.addView(android.widget.Button(this).apply { minHeight = dp(48); text = "← Back"; contentDescription = "Back"; isAllCaps = false; setOnClickListener { finish() } })
        col.addView(TextView(this).apply { text = "Auto start log"; textSize = 22f; setTextColor(ink()); isFocusable = true })
        note = TextView(this).apply { textSize = 14f; setTextColor(ink()); setPadding(0, dp(8), 0, dp(8)) }
        col.addView(note)
        lines = TextView(this).apply { textSize = 12f; setTextColor(ink()); typeface = android.graphics.Typeface.MONOSPACE; setTextIsSelectable(true) }
        col.addView(lines)
        setContentView(ScrollView(this).apply { addView(col) })
    }

    override fun onResume() { super.onResume(); ui.post(tick) }
    override fun onPause() { ui.removeCallbacks(tick); super.onPause() }

    private fun render() {
        val all = AutoLog.read(this)
        note.text = if (all.isEmpty()) "Nothing logged yet: the adapter has not appeared, and nothing has been started or stopped."
        else "Newest first, the last ${all.size} lines. Each time is local, then Z. The whole file is on the phone as files/autostart.log (./pull-phone-log.sh copies it)."
        lines.text = all.joinToString("\n\n")
    }
}
