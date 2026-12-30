// EntryDialog.kt: editing one logged entry, and the small things its dialog shares with the main screen (the carrier list,
// the names on the buttons and the look of a chosen one).
package triplog.phone

import android.app.Activity
import android.app.AlertDialog
import android.graphics.Color
import android.graphics.Typeface
import android.text.InputType
import android.view.ViewGroup
import android.widget.ArrayAdapter
import android.widget.AutoCompleteTextView
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.Toast
import org.json.JSONObject
import tripphone.App
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

internal val carriers = listOf("roadie", "doordash", "spark", "other")

internal fun label(a: String) = when (a) {
    "staging_zone" -> "Staging"
    "doordash" -> "DoorDash"
    else -> a.replaceFirstChar { it.uppercase() }
}

private fun Activity.toast(t: String) = Toast.makeText(this, t, Toast.LENGTH_LONG).show()

/** A chosen chip: filled colour AND a check mark and bold type, so the choice does not depend on seeing colour. */
internal fun mark(b: Button, on: Boolean, name: String, colour: String) {
    b.text = if (on) "✓ $name" else name
    b.setTypeface(null, if (on) Typeface.BOLD else Typeface.NORMAL)
    b.setBackgroundColor(if (on) Color.parseColor(colour) else Color.LTGRAY)
    b.setTextColor(if (on) Color.WHITE else Color.BLACK)
    b.contentDescription = if (on) "$name, selected" else name
}

/** The dialog for one logged entry, used by the main screen and by a shift in History: carrier, odometer, time, vendor, pay,
 * expense, note, and Delete. [changed] redraws the screen after Save or Delete. */
internal fun Activity.editEntry(app: App, e: JSONObject, changed: () -> Unit) {
    val clock = SimpleDateFormat("HH:mm", Locale.US)
    val pay = EditText(this).apply { hint = "Pay $"; inputType = InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_DECIMAL
        if (e.getInt("pay_cents") > 0) setText(ScreenRules.centsText(e.getInt("pay_cents").toLong())) }
    val exp = EditText(this).apply { hint = "Expense $"; inputType = InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_DECIMAL
        if (e.getInt("expense_cents") > 0) setText(ScreenRules.centsText(e.getInt("expense_cents").toLong())) }
    val note = EditText(this).apply { hint = "Note"; setText(e.optString("note")) }
    val vend = AutoCompleteTextView(this).apply { hint = "Vendor"; threshold = 1; setSingleLine(); setText(e.optString("vendor"))
        inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_WORDS
        val a = org.json.JSONArray(app.vendors()); setAdapter(ArrayAdapter(this@editEntry, android.R.layout.simple_dropdown_item_1line, List(a.length()) { a.getString(it) })) }
    val odo = EditText(this).apply { hint = "Odometer"; textSize = 28f; inputType = InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_DECIMAL
        if (!e.isNull("odometer")) setText(ScreenRules.fmtOdo(e.getDouble("odometer"))) }
    val time = EditText(this).apply { hint = "HH:mm"; textSize = 28f; inputType = InputType.TYPE_CLASS_DATETIME or InputType.TYPE_DATETIME_VARIATION_TIME
        setText(clock.format(Date(e.getLong("at_ms")))) }
    // The entry's carrier, apart from the one chosen for the next entry. Tapping the chosen one again clears it.
    var who = e.optString("carrier")
    val whoRow = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
    fun paintWho() { for (i in 0 until whoRow.childCount) { val b = whoRow.getChildAt(i) as Button; mark(b, b.tag == who, label(b.tag as String), "#2E7D32") } }
    carriers.forEach { c ->
        whoRow.addView(Button(this).apply {
            tag = c; isAllCaps = false; textSize = 12f
            setOnClickListener { who = if (who == c) "" else c; paintWho() }
        }, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
    }
    paintWho()
    val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(48, 16, 48, 0)
        addView(whoRow); addView(odo); addView(time); addView(vend); addView(pay); addView(exp); addView(note) }
    AlertDialog.Builder(this).setTitle(label(e.getString("action")) + " " + clock.format(Date(e.getLong("at_ms")))).setView(col)
        .setPositiveButton("Save") { _, _ ->
            fun cents(t: EditText) = ScreenRules.cents(t.text.toString())
            val id = e.getString("id")
            app.updateEntry(id, vend.text.toString(), cents(pay), cents(exp), note.text.toString().trim())
            if (who != e.optString("carrier")) app.setCarrier(id, who)
            val v = odo.text.toString().replace(",", "").trim().toDoubleOrNull() ?: Double.NaN
            val old = if (e.isNull("odometer")) Double.NaN else e.getDouble("odometer")
            if (!(v.isNaN() && old.isNaN()) && v != old) app.setOdometer(id, v)
            if (time.text.toString().trim() != clock.format(Date(e.getLong("at_ms")))) {
                val t = ScreenRules.parseTime(time.text.toString(), e.getLong("at_ms"))
                if (t == null) toast("Not saved: the time is not understood. Type it like 14:05.")
                else try { app.setTime(id, t) } catch (x: Exception) { toast("Time not saved: ${x.message}") }
            }
            changed()
        }
        .setNeutralButton("Delete") { _, _ -> app.undo(e.getString("id")); changed() }
        .setNegativeButton("Cancel", null).show()
}
