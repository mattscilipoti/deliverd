// HistoryActivity.kt: the shifts so far. A list (newest first) with the totals on top, one card per shift: when, how long, miles,
// pay, expenses, the car and carrier. Tap a card for the shift's detail: the same figures in full (net, per hour, per mile, breaks,
// odometer start and end) and every entry in order. Tap an entry to edit it; an ended shift also has its end and pay to edit.
package triplog.phone

import android.app.Activity
import android.graphics.Color
import android.graphics.Typeface
import android.os.Bundle
import android.view.View
import android.view.ViewGroup
import android.view.WindowInsets
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import org.json.JSONObject
import tripphone.App
import tripphone.Tripphone
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

class HistoryActivity : Activity() {
    private lateinit var col: LinearLayout
    private lateinit var app: App
    private val ink = Color.parseColor("#4A4A4A") // secondary text: 8.9:1 on white
    private val day = SimpleDateFormat("EEE d MMM", Locale.US)
    private val clock = SimpleDateFormat("HH:mm", Locale.US)
    private var openId: String? = null // the shift whose detail is showing

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        app = Tripphone.open(filesDir.absolutePath)
        col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(24, 24, 24, 24) }
        col.setOnApplyWindowInsetsListener { v, insets ->
            val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
            v.setPadding(24 + bars.left, 24 + bars.top, 24 + bars.right, 24 + bars.bottom)
            WindowInsets.CONSUMED
        }
        setContentView(ScrollView(this).apply { addView(col) })
        list()
    }

    override fun onDestroy() { app.close(); super.onDestroy() }

    @Deprecated("Deprecated in Java")
    override fun onBackPressed() { if (openId != null) list() else super.onBackPressed() } // detail back to the list first

    private fun text(t: String, size: Float, bold: Boolean = false, color: Int = Color.BLACK, pad: Int = 6) = TextView(this).apply {
        text = t; textSize = size; setTextColor(color); setPadding(0, pad, 0, pad); if (bold) setTypeface(typeface, Typeface.BOLD)
    }

    private fun dur(sec: Long) = "${sec / 3600}h${"%02d".format(sec % 3600 / 60)}"
    private fun money(cents: Long) = "$%.2f".format(cents / 100.0)
    private fun mi(v: Double) = if (v > 0) "%.1f mi".format(v) else "— mi"
    private fun rate(v: Double?, unit: String) = if (v == null) "—" else "$%.2f%s".format(v, unit)

    private fun list() {
        openId = null
        col.removeAllViews()
        col.addView(Button(this).apply { text = "← Back"; isAllCaps = false; setOnClickListener { finish() } })
        col.addView(text("History", 26f, true))
        val h = JSONObject(app.history())
        val t = h.getJSONObject("totals")
        col.addView(text("${t.getInt("sessions")} shifts · ${dur(t.getLong("duration_sec"))} · ${mi(t.getDouble("miles"))}\n" +
            "${t.getInt("deliveries")} deliveries · ${money(t.getLong("gross_cents"))} pay · ${money(t.getLong("expense_cents"))} expenses · ${money(t.getLong("net_cents"))} net", 18f, true))
        val ss = h.getJSONArray("sessions")
        if (ss.length() == 0) col.addView(text("No shifts yet. The first Save on the main screen starts one.", 16f, color = ink))
        for (i in 0 until ss.length()) col.addView(card(ss.getJSONObject(i)))
    }

    private fun card(s: JSONObject): LinearLayout {
        val started = Date(s.getLong("started_ms"))
        val open = s.isNull("ended_ms")
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(20, 14, 20, 14)
            setBackgroundColor(if (open) Color.parseColor("#E8F5E9") else Color.parseColor("#F2F2F2"))
            isClickable = true; setOnClickListener { detail(s.getString("id")) } }
        box.layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = 16 }
        val who = listOf(s.optString("vehicle"), s.optString("carrier")).filter { it.isNotEmpty() }.joinToString(" · ")
        box.addView(text("${day.format(started)}  ${clock.format(started)}" + (if (open) "   ● open" else "") + (if (who.isNotEmpty()) "   $who" else "") + Sync.lineEnd(s), 18f, true))
        box.addView(text("${dur(s.getLong("duration_sec"))}  ·  ${mi(s.getDouble("miles"))}  ·  ${money(s.getLong("gross_cents"))}" +
            (if (s.getLong("expense_cents") > 0) "  (−${money(s.getLong("expense_cents"))})" else ""), 17f))
        box.addView(text("${s.getInt("deliveries")} deliveries" + (if (s.getInt("cancels") > 0) ", ${s.getInt("cancels")} canceled" else "") + ", ${s.getInt("entries")} entries   ›", 14f, color = ink))
        return box
    }

    private fun detail(id: String) {
        openId = id
        col.removeAllViews()
        val d = JSONObject(app.sessionDetail(id))
        val s = d.getJSONObject("session")
        val started = Date(s.getLong("started_ms"))
        col.addView(Button(this).apply { text = "← History"; isAllCaps = false; setOnClickListener { list() } })
        col.addView(text("${day.format(started)}  ${clock.format(started)}" + (if (s.isNull("ended_ms")) "  (open)" else "  to  ${clock.format(Date(s.getLong("ended_ms")))}") + Sync.lineEnd(s), 22f, true))
        val who = listOf(s.optString("vehicle"), s.optString("carrier")).filter { it.isNotEmpty() }.joinToString(" · ")
        if (who.isNotEmpty()) col.addView(text(who, 18f, color = ink))
        fun nul(k: String): Double? = if (s.isNull(k)) null else s.getDouble(k)
        val odo = listOfNotNull(nul("start_odometer")?.let { "start %,.0f".format(it) }, nul("end_odometer")?.let { "end %,.0f".format(it) }).joinToString(", ")
        col.addView(text("Duration  ${dur(s.getLong("duration_sec"))}" + (if (s.getLong("break_sec") > 0) "  (breaks ${dur(s.getLong("break_sec"))})" else "") +
            "\nMiles  ${mi(s.getDouble("miles"))}" + (if (odo.isNotEmpty()) "  ($odo)" else "") +
            "\nPay  ${money(s.getLong("gross_cents"))}   Expenses  ${money(s.getLong("expense_cents"))}   Net  ${money(s.getLong("net_cents"))}" +
            (if (s.getLong("reported_cents") > 0) "\nShift paid  ${money(s.getLong("reported_cents"))}  (as typed when it ended)" else "") +
            "\nPer hour  ${rate(nul("gross_per_hour"), "")} pay, ${rate(nul("net_per_hour"), "")} net   Per mile  ${rate(nul("gross_per_mile"), "")}" +
            "\n${s.getInt("deliveries")} deliveries" + (if (s.getInt("cancels") > 0) ", ${s.getInt("cancels")} canceled" else ""), 18f))
        if (!s.isNull("ended_ms")) col.addView(Button(this).apply { text = "Edit end time and pay"; isAllCaps = false; setOnClickListener { editEnd(s) } })
        col.addView(text("Entries (tap one to edit)", 20f, true, pad = 14))
        val es = d.getJSONArray("entries")
        for (i in 0 until es.length()) {
            val e = es.getJSONObject(i)
            val odoTxt = if (e.isNull("odometer")) "—" else "%,.0f".format(e.getDouble("odometer"))
            col.addView(text("${clock.format(Date(e.getLong("at_ms")))}  $odoTxt  ${ScreenRules.withCarrier(e.optString("carrier_abbrev"), e.getString("abbrev"))}" +
                (if (e.optString("reason").isNotEmpty()) " (${e.getString("reason")})" else "") +
                (if (e.optString("vendor").isNotEmpty()) "  ·  ${e.getString("vendor")}" else "") +
                (if (e.getInt("pay_cents") > 0) "  ${money(e.getLong("pay_cents"))}" else "") +
                (if (e.getInt("expense_cents") > 0) "  ${e.optString("expense_kind", "exp")} ${money(e.getLong("expense_cents"))}" else "") +
                (if (e.optString("note").isNotEmpty()) "  ✎ ${e.getString("note")}" else "") + Sync.lineEnd(e), 17f, pad = 10).apply {
                // Deleting a shift's last entry removes the shift: then there is only the list to go back to.
                setOnClickListener { editEntry(app, e) { try { detail(id) } catch (x: Exception) { list() } } }
            })
        }
    }

    /** A dialog to correct an ended shift's end time (on the day it ended, 24-hour HH:mm), end odometer and what it paid. */
    private fun editEnd(s: JSONObject) {
        val ended = Date(s.getLong("ended_ms"))
        val num = android.text.InputType.TYPE_CLASS_NUMBER or android.text.InputType.TYPE_NUMBER_FLAG_DECIMAL
        fun box(hint: String, type: Int, v: String) = android.widget.EditText(this).apply { this.hint = hint; inputType = type; textSize = 24f; setText(v); setSelectAllOnFocus(true) }
        val timeBox = box("End time HH:mm", android.text.InputType.TYPE_CLASS_DATETIME or android.text.InputType.TYPE_DATETIME_VARIATION_TIME, clock.format(ended))
        val odo = box("End odometer (optional)", num, if (s.isNull("end_odometer")) "" else "%.0f".format(s.getDouble("end_odometer")))
        val pay = box("Shift pay $ (optional)", num, if (s.getLong("reported_cents") > 0) "%.2f".format(Locale.US, s.getLong("reported_cents") / 100.0) else "")
        val d = resources.displayMetrics.density
        val v = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding((20 * d).toInt(), (8 * d).toInt(), (20 * d).toInt(), 0)
            addView(TextView(this@HistoryActivity).apply { text = "Ended on ${day.format(ended)}"; textSize = 16f; setTextColor(ink) }); addView(timeBox); addView(odo); addView(pay) }
        val err = TextView(this).apply { textSize = 17f; setTypeface(typeface, Typeface.BOLD); setTextColor(MainActivity.ERROR); visibility = View.GONE }
        v.addView(err)
        val dlg = android.app.AlertDialog.Builder(this).setTitle("Edit shift end").setView(v)
            .setPositiveButton("Save", null).setNegativeButton("Cancel", null).show()
        // Set after show() so a mistake keeps the dialog open with the reason in red (a toast is gone before it is read, and the typing with it).
        dlg.getButton(android.app.AlertDialog.BUTTON_POSITIVE).setOnClickListener {
            fun bad(why: String, f: View) { err.text = why; err.visibility = View.VISIBLE; f.requestFocus(); err.announceForAccessibility(why) }
            val m = Regex("""^(\d{1,2}):?(\d{2})$""").find(timeBox.text.toString().trim())
            val h = m?.groupValues?.get(1)?.toInt() ?: -1; val mi = m?.groupValues?.get(2)?.toInt() ?: -1
            val o = odo.text.toString().replace(",", "").trim(); val p = pay.text.toString().replace(",", "").trim().removePrefix("$")
            when {
                h !in 0..23 || mi !in 0..59 -> return@setOnClickListener bad("Not saved: the time must be like 17:26.", timeBox)
                o.isNotEmpty() && o.toDoubleOrNull() == null -> return@setOnClickListener bad("Not saved: the odometer is not a number.", odo)
                p.isNotEmpty() && (p.toDoubleOrNull() == null || p.toDouble() < 0) -> return@setOnClickListener bad("Not saved: the pay is not an amount like 42.96.", pay)
            }
            val c = java.util.Calendar.getInstance().apply { time = ended; set(java.util.Calendar.HOUR_OF_DAY, h); set(java.util.Calendar.MINUTE, mi); set(java.util.Calendar.SECOND, 0) }
            try {
                app.editSession(s.getString("id"), c.timeInMillis, o.toDoubleOrNull() ?: Double.NaN, Math.round((p.toDoubleOrNull() ?: 0.0) * 100))
            } catch (e: Exception) { return@setOnClickListener bad("Not saved: ${e.message}", timeBox) } // e.g. an end before the start
            dlg.dismiss(); detail(s.getString("id"))
        }
    }
}
