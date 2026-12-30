// MainActivity.kt: the one screen. Pick an action and a review panel opens with the time (the moment of the tap),
// the odometer (asked from the obdx logger; it fills in when the reading arrives, about 5 s), the vendor, and what
// the action calls for (pay on a pickup, a toll or parking on a delivery, a reason on a cancel) and a note, all
// editable; Save confirms and writes the entry, Cancel drops it. The odometer cannot be trusted to arrive, so
// nothing is saved until the driver says so, and a blank odometer is allowed.
// Voice: once the panel opens the microphone walks the fields in order; speak a value, or say "skip" (or stay
// quiet: a field that already has a good value is accepted after 3 s) to go on, "clear" to blank one, "save" or
// "cancel" at any time. Touching a field stops the walk so it can be typed. Pay and notes of saved entries are
// edited by tapping them in the list. Plain views, like the obdx logger's screen.
package triplog.phone

import android.Manifest
import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.graphics.Color
import android.graphics.Typeface
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.text.InputType
import android.view.Gravity
import android.view.HapticFeedbackConstants
import android.view.View
import android.view.WindowInsets
import android.view.ViewGroup
import android.widget.ArrayAdapter
import android.widget.AutoCompleteTextView
import android.widget.Button
import android.widget.EditText
import android.widget.GridLayout
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.Toast
import android.widget.TextView
import org.json.JSONArray
import org.json.JSONObject
import tripphone.App
import tripphone.Tripphone
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

private typealias F = Field

/** A button whose label is turned a quarter turn, reading upward, for a tall narrow button. Its width and height are measured swapped. */
class VerticalButton(context: android.content.Context) : Button(context) {
    override fun onMeasure(widthSpec: Int, heightSpec: Int) {
        super.onMeasure(heightSpec, widthSpec)
        setMeasuredDimension(measuredHeight, measuredWidth)
    }
    override fun onDraw(canvas: android.graphics.Canvas) {
        val l = layout ?: return
        paint.color = currentTextColor; paint.drawableState = drawableState
        canvas.save()
        canvas.translate(0f, height.toFloat()); canvas.rotate(-90f)
        canvas.translate(0f, (width - l.height) / 2f)
        l.draw(canvas)
        canvas.restore()
    }
}

class MainActivity : Activity() {
    companion object {
        val ERROR = Color.parseColor("#B71C1C") // a failed check: 7.1:1 on white
        val NOTICE = Color.parseColor("#B34700") // dark orange for "type it": 5.5:1 on white (a bright orange would be about 2:1)
        val INFO = Color.parseColor("#4A4A4A") // secondary text: 8.9:1 on white (the stock grey was 3.5:1, below the 4.5:1 minimum)
    }

    private lateinit var app: App
    private lateinit var summary: TextView
    private lateinit var panelSummary: TextView // the same summary line as the top, just below the buttons of the review panel
    private lateinit var carrierRow: LinearLayout
    private lateinit var actions: LinearLayout // the action buttons: hidden while a draft is open
    private lateinit var panel: LinearLayout   // the review panel for the draft
    private lateinit var panelTitle: TextView
    private lateinit var odoStatus: TextView
    private lateinit var more: GridLayout
    private lateinit var undoBar: LinearLayout
    private lateinit var undoText: TextView
    private lateinit var list: LinearLayout
    private lateinit var addressLine: TextView
    private lateinit var vendorBox: AutoCompleteTextView

    /** An entry being reviewed: what was tapped, when, and where the phone was. Nothing is stored until Save. */
    private class Draft(val action: String, val tapMs: Long, var lat: Double, var lon: Double, val asked: Boolean)
    private var draft: Draft? = null
    private val rows = mutableMapOf<F, View>()     // each field's caption and input, for showing and highlighting
    private var fields = listOf<F>()               // the fields of the open draft, in the order the voice walks them
    private var cursor = -1                        // the field being asked for by voice; -1: not walking
    private var retries = 0
    private var voiceOn = true
    private lateinit var voiceBtn: Button
    private lateinit var skipBtn: Button
    private lateinit var voiceStatus: TextView
    private lateinit var payBox: EditText
    private lateinit var expenseBox: EditText
    private lateinit var noteBox: EditText
    private lateinit var kindGrid: GridLayout
    private lateinit var reasonGrid: GridLayout
    private var kindPick: String? = null
    private var reasonPick: String? = null
    private val reasonList: List<String> by lazy { strings(Tripphone.reasons()) }
    private val kindList: List<String> by lazy { strings(Tripphone.expenseKinds()) }
    private val speech: Speech by lazy { Speech(this, { ui.removeCallbacks(silence) }, { heard(it) }, { failed(it) }) }
    private val silence: Runnable = Runnable { speech.stop(); onSilence() }
    private var waitingOdo = false // the draft asked for a read and none has arrived (or timed out) yet
    private val pollOdo = object : Runnable {
        override fun run() { checkDraftOdo(); if (draft != null && waitingOdo) ui.postDelayed(this, 1000) }
    }
    private var addressAt = 0L // when the address was last looked up; 0 while a lookup is running or none was made
    private var addressBusy = false
    private val ui = Handler(Looper.getMainLooper())
    private val carriers = listOf("roadie", "doordash", "spark", "other")
    private var carrier = ""
    private lateinit var vehicleRow: LinearLayout
    private var vehicles = listOf<Pair<String, String>>() // short name to the logger's vehicle id
    private var loggerCar: String? = null // the car the obdx logger is recording now (a chip name), or null
    private var loggerCarId = ""           // its logger id: a change of car lifts the driver's override
    private var overridden = false         // the driver chose a car other than the logger's: leave it until the logger's car changes
    private lateinit var autoNote: TextView
    private var otherName = ""            // for the Other chip: the logger's own name for the car (written on the shift), "" when not known
    private var vehicle = "" // the car being driven; the open shift keeps it, and every new shift starts with it
    private lateinit var odoBox: EditText
    private lateinit var scroll: ScrollView
    private var focusedBox: View? = null
    private lateinit var panelError: TextView
    private lateinit var setLoggerOdo: android.widget.CheckBox // explicit, off by default: also set the obdx logger's odometer to this entry's
    private lateinit var fieldsCol: LinearLayout // the panel's fields, left of the tall Save button
    private lateinit var fieldsBody: LinearLayout // fieldsCol and the Save button side by side
    private lateinit var btnRow: LinearLayout // Cancel and Skip, under them
    private lateinit var timeBox: EditText
    private var odoEdited = false  // the driver typed in the odometer box: a reading that arrives later must not replace it
    private var timeEdited = false // the driver changed the time: it is used instead of the moment of the tap
    private var setting = false    // true while the program (not the driver) changes a box
    private var lastOdo: Double? = null
    private var undoId: String? = null
    private val hideUndo = Runnable { undoBar.visibility = View.GONE; undoId = null }
    private val clock = SimpleDateFormat("HH:mm", Locale.US)
    private val tick = object : Runnable {
        override fun run() { render(); ui.postDelayed(this, 5_000) }
    }

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        app = Tripphone.open(filesDir.absolutePath)
        val dp = resources.displayMetrics.density
        fun px(n: Int) = (n * dp).toInt()
        val root = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(px(12), px(12), px(12), px(8)) }
        // Android 15+ draws under the status and navigation bars: pad by their size (as the obdx logger does).
        root.setOnApplyWindowInsetsListener { v, insets ->
            val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
            v.setPadding(px(12) + bars.left, px(12) + bars.top, px(12) + bars.right, px(8) + bars.bottom)
            WindowInsets.CONSUMED
        }

        devBanner(this)?.let { root.addView(it) }
        summary = TextView(this).apply { textSize = 20f }
        // The summary on the left, the menu (☰) on the right.
        val top = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL }
        top.addView(summary, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        top.addView(TextView(this).apply {
            text = "☰"; textSize = 30f; setTextColor(Color.BLACK); gravity = Gravity.CENTER; setPadding(px(14), px(4), px(10), px(4))
            minimumWidth = px(48); minimumHeight = px(48); contentDescription = "Menu"
            setOnClickListener { v ->
                val pm = android.widget.PopupMenu(this@MainActivity, v)
                pm.menu.add(0, 1, 0, "History (shifts and summaries)")
                pm.menu.add(0, 2, 0, "Sync")
                pm.setOnMenuItemClickListener {
                    when (it.itemId) {
                        1 -> { startActivity(Intent(this@MainActivity, HistoryActivity::class.java)); true }
                        2 -> { startActivity(Intent(this@MainActivity, SyncActivity::class.java)); true }
                        else -> false
                    }
                }
                pm.show()
            }
        })
        root.addView(top)

        carrierRow = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
        carriers.forEach { c ->
            carrierRow.addView(Button(this).apply {
                text = label(c); tag = c; isAllCaps = false; textSize = 12f
                setOnClickListener { carrier = c; paintCarriers() }
            }, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        }
        root.addView(carrierRow)

        val vs = JSONArray(Tripphone.vehicles())
        vehicles = (0 until vs.length()).map { vs.getJSONObject(it).let { o -> o.getString("name") to o.getString("logger") } }
        vehicle = getPreferences(MODE_PRIVATE).getString("vehicle", null)?.takeIf { v -> vehicles.any { it.first == v } } ?: vehicles.first().first
        vehicleRow = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
        vehicles.forEach { (name, _) ->
            vehicleRow.addView(Button(this).apply {
                text = name; tag = name; isAllCaps = false
                setOnClickListener { pickVehicle(name) }
            }, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        }
        root.addView(vehicleRow)
        autoNote = TextView(this).apply { textSize = 14f; setTextColor(INFO); setPadding(px(4), 0, 0, px(2)); visibility = View.GONE }
        root.addView(autoNote)
        paintVehicles()

        // The review panel: opens when an action is tapped, in place of the action buttons.
        fun bigBox(hint: String, type: Int, edited: () -> Unit) = EditText(this).apply {
            this.hint = hint; inputType = type; textSize = 28f; gravity = Gravity.CENTER; setSelectAllOnFocus(true)
            addTextChangedListener(object : android.text.TextWatcher {
                override fun afterTextChanged(e: android.text.Editable?) { if (!setting) edited() }
                override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            })
        }
        fun caption(t: String) = TextView(this).apply {
            text = t; setPadding(px(4), px(10), 0, 0)
            if (t == "Odometer") { textSize = 22f; setTypeface(typeface, Typeface.BOLD); setTextColor(Color.BLACK) } // the figure that matters most
            else { textSize = 16f; setTextColor(INFO) }
        }
        fun row(f: F, title: String, vararg v: View) = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL; addView(caption(title)); v.forEach { addView(it) }; rows[f] = this
        }
        fun money(hint: String) = bigBox(hint, InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_DECIMAL) {}
        fun chips(options: List<String>, pick: (String) -> Unit) = GridLayout(this).apply {
            columnCount = 3
            options.forEach { o ->
                addView(Button(this@MainActivity).apply { text = label(o); tag = o; isAllCaps = false; textSize = 16f; setOnClickListener { pick(o) } },
                    GridLayout.LayoutParams(GridLayout.spec(GridLayout.UNDEFINED, 1f), GridLayout.spec(GridLayout.UNDEFINED, 1f)).apply { width = 0; setMargins(px(2), px(2), px(2), px(2)) })
            }
        }
        timeBox = bigBox("HH:mm", InputType.TYPE_CLASS_DATETIME or InputType.TYPE_DATETIME_VARIATION_TIME) { timeEdited = true }
        odoBox = bigBox("Odometer", InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_DECIMAL) { odoEdited = true; waitingOdo = false; showOdoStatus("Odometer typed") }
        odoBox.textSize = 48f; odoBox.setTypeface(odoBox.typeface, Typeface.BOLD); odoBox.setTextColor(Color.BLACK)
        odoBox.setBackgroundResource(android.R.drawable.edit_text); odoBox.contentDescription = "Odometer, miles"
        odoStatus = TextView(this).apply { textSize = 17f; setTextColor(INFO); setPadding(px(4), px(2), px(4), px(4)) }
        vendorBox = AutoCompleteTextView(this).apply {
            hint = "Vendor (store)"; textSize = 22f; threshold = 1; setSingleLine()
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_WORDS
        }
        payBox = money("Pay $ (optional)")
        expenseBox = money("Amount $")
        noteBox = EditText(this).apply { hint = "Note (optional)"; textSize = 20f; inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_SENTENCES or InputType.TYPE_TEXT_FLAG_MULTI_LINE }
        kindGrid = chips(kindList) { kindPick = if (kindPick == it) null else it; paintChips() }
        reasonGrid = chips(reasonList) { reasonPick = if (reasonPick == it) null else it; paintChips() }
        // Touching a field to type stops the voice walk.
        listOf<View>(timeBox, odoBox, vendorBox, payBox, expenseBox, noteBox).forEach { v -> v.setOnFocusChangeListener { _, f -> if (f) { stopWalk(); focusedBox = v; revealWithNext(v) } } }

        voiceBtn = Button(this).apply { isAllCaps = false; textSize = 16f; setOnClickListener { setVoice(!voiceOn) } }
        voiceStatus = TextView(this).apply { textSize = 16f; setTextColor(Color.parseColor("#1B5E20")); setPadding(px(4), 0, 0, px(4)) }
        panelTitle = TextView(this).apply { textSize = 30f; gravity = Gravity.CENTER; setPadding(0, px(8), 0, px(4)) }
        panel = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL; visibility = View.GONE; isFocusableInTouchMode = true
            addView(LinearLayout(this@MainActivity).apply {
                orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL
                addView(panelTitle, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
                addView(voiceBtn)
            })
            addView(voiceStatus)
            fieldsCol = LinearLayout(this@MainActivity).apply { orientation = LinearLayout.VERTICAL
                addView(row(F.VENDOR, "Vendor", vendorBox))
                setLoggerOdo = android.widget.CheckBox(this@MainActivity).apply { text = "Also set the obdx logger's odometer to this"; textSize = 17f; setTextColor(Color.BLACK) }
                addView(row(F.ODO, "Odometer", odoBox, odoStatus, setLoggerOdo))
                addView(row(F.TIME, "Time", timeBox))
                addView(row(F.PAY, "Pay (optional)", payBox))
                addView(row(F.EXP_KIND, "Expense (optional)", kindGrid))
                addView(row(F.EXP_AMOUNT, "Expense amount", expenseBox))
                addView(row(F.REASON, "Reason for the cancel (optional)", reasonGrid))
                addView(row(F.NOTE, "Note", noteBox))
                panelError = TextView(this@MainActivity).apply { textSize = 18f; setTypeface(typeface, Typeface.BOLD); setTextColor(ERROR); visibility = View.GONE; setPadding(px(4), px(8), px(4), 0) }
                addView(panelError)
            }
            // Save stands on its side, as tall as the fields, to the right of them: the thumb finds it without reaching down.
            val saveBtn = Button(this@MainActivity).apply { text = "Save"; isAllCaps = false; textSize = 22f; contentDescription = "Save"
                setBackgroundColor(Color.parseColor("#2E7D32")); setTextColor(Color.WHITE); setOnClickListener { saveDraft() } }
            fieldsBody = LinearLayout(this@MainActivity).apply { orientation = LinearLayout.HORIZONTAL
                addView(fieldsCol, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
                // Skip (voice walk only) stands beside Save, its label turned to read upward.
                skipBtn = VerticalButton(this@MainActivity).apply { text = "Skip"; isAllCaps = false; textSize = 20f; contentDescription = "Skip this field"
                    visibility = View.GONE; setOnClickListener { advance() } }
                addView(skipBtn, LinearLayout.LayoutParams(px(64), ViewGroup.LayoutParams.MATCH_PARENT).apply { setMargins(px(8), px(10), 0, 0) })
                addView(saveBtn, LinearLayout.LayoutParams(px(96), ViewGroup.LayoutParams.MATCH_PARENT).apply { setMargins(px(8), px(10), 0, 0) }) }
            addView(fieldsBody)
            btnRow = LinearLayout(this@MainActivity).apply {
                orientation = LinearLayout.HORIZONTAL; setPadding(0, px(8), 0, px(8))
                addView(Button(this@MainActivity).apply { text = "Cancel"; isAllCaps = false; textSize = 16f; setOnClickListener { cancelDraft() } },
                    LinearLayout.LayoutParams(0, px(56), 1f))
            }
            addView(btnRow)
            panelSummary = TextView(this@MainActivity).apply { textSize = 22f; setTypeface(typeface, Typeface.BOLD); setTextColor(Color.BLACK); gravity = Gravity.CENTER; setPadding(0, px(4), 0, px(12)) }
            addView(panelSummary)
        }
        voiceOn = getPreferences(MODE_PRIVATE).getBoolean("voice", true)
        paintVoice()
        root.addView(panel)

        fun grid(actions: List<String>) = GridLayout(this).apply {
            columnCount = 2
            actions.forEach { a ->
                addView(actionButton(a, px(68)), GridLayout.LayoutParams(
                    GridLayout.spec(GridLayout.UNDEFINED, 1f), GridLayout.spec(GridLayout.UNDEFINED, 1f)
                ).apply { width = 0; height = px(68); setMargins(px(3), px(3), px(3), px(3)) })
            }
        }
        actions = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        actions.addView(grid(listOf("pickup", "delivery", "break", "gas", "home", "staging_zone")))
        more = grid(listOf("accepted", "business", "cancel", "office", "return")).apply { visibility = View.GONE }
        actions.addView(Button(this).apply {
            text = "More…"; isAllCaps = false
            setOnClickListener { more.visibility = if (more.visibility == View.GONE) View.VISIBLE else View.GONE }
        })
        actions.addView(more)
        root.addView(actions)

        undoText = TextView(this).apply { textSize = 16f; setTextColor(Color.WHITE) }
        undoBar = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL
            setBackgroundColor(Color.parseColor("#37474F")); setPadding(px(12), px(4), px(4), px(4))
            visibility = View.GONE
            addView(undoText, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            addView(Button(this@MainActivity).apply { text = "UNDO"; setOnClickListener { undo() } })
        }
        root.addView(undoBar)

        list = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        root.addView(list) // the whole page scrolls (below), so no button can ever be pushed off the screen
        root.addView(Button(this).apply { text = "End shift"; isAllCaps = false; setOnClickListener { endShift() } })
        addressLine = TextView(this).apply { textSize = 14f; setTextColor(INFO); gravity = Gravity.CENTER; setPadding(0, px(2), 0, 0) }
        root.addView(addressLine)
        // Which build this is (commit, uncommitted changes, UTC build time): compare with what build.sh printed.
        root.addView(TextView(this).apply {
            textSize = 13f; setTextColor(INFO); gravity = Gravity.CENTER
            text = "triplog " + try { packageManager.getPackageInfo(packageName, 0).versionName } catch (e: Exception) { "?" }
        })
        scroll = ScrollView(this).apply { isFillViewport = true; addView(root) }
        // The keyboard covers the bottom of the page: pad by its height (a no-op where the system already resizes), then show the focused field again.
        scroll.setOnApplyWindowInsetsListener { v, ins ->
            v.setPadding(0, 0, 0, ins.getInsets(android.view.WindowInsets.Type.ime()).bottom)
            focusedBox?.let { f -> if (f.hasFocus()) revealWithNext(f) }
            ins
        }
        setContentView(scroll)

        // Back closes an open draft instead of leaving the app.
        onBackInvokedDispatcher.registerOnBackInvokedCallback(android.window.OnBackInvokedDispatcher.PRIORITY_DEFAULT) {
            if (draft != null) cancelDraft() else finish()
        }

        if (!Gps.allowed(this)) requestPermissions(arrayOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION), 1)
    }

    /** One sync round in the background (never waits for it); redraws if other devices changed rows. */
    // The round may end after the screen is gone, with the database closed: then there is nothing to redraw.
    private fun syncSoon() = Sync.now(this) { if (!isDestroyed && it.optInt("merged") > 0) { refreshVendors(); render() } }
    private val syncAfterSave = Runnable { syncSoon() }

    override fun onResume() { super.onResume(); syncSoon(); refreshVendors(); ui.post(tick); if (draft != null && waitingOdo) ui.post(pollOdo) }
    override fun onPause() { super.onPause(); ui.removeCallbacks(syncAfterSave); syncSoon(); ui.removeCallbacks(tick); if (draft != null) { stopWalk(); speech.close() } }
    override fun onDestroy() { super.onDestroy(); speech.close(); app.close() }

    private fun label(a: String) = when (a) {
        "staging_zone" -> "Staging"
        "doordash" -> "DoorDash"
        else -> a.replaceFirstChar { it.uppercase() }
    }

    private fun actionButton(a: String, height: Int) = Button(this).apply {
        text = label(a); textSize = 22f; isAllCaps = false
        setOnClickListener { it.performHapticFeedback(HapticFeedbackConstants.CONFIRM); startDraft(a) }
    }

    /** A chosen chip: filled colour AND a check mark and bold type, so the choice does not depend on seeing colour. */
    private fun mark(b: Button, on: Boolean, name: String, colour: String) {
        b.text = if (on) "✓ $name" else name
        b.setTypeface(null, if (on) Typeface.BOLD else Typeface.NORMAL)
        b.setBackgroundColor(if (on) Color.parseColor(colour) else Color.LTGRAY)
        b.setTextColor(if (on) Color.WHITE else Color.BLACK)
        b.contentDescription = if (on) "$name, selected" else name
    }

    private fun paintCarriers() {
        for (i in 0 until carrierRow.childCount) {
            val v = carrierRow.getChildAt(i) as Button
            mark(v, v.tag == carrier, label(v.tag as String), "#2E7D32")
        }
    }

    /** The selected chip is green and says "auto" when the obdx logger's car chose it, blue when the driver did. */
    private fun paintVehicles() {
        val auto = loggerCar != null && !overridden && vehicle == loggerCar
        for (i in 0 until vehicleRow.childCount) {
            val v = vehicleRow.getChildAt(i) as Button
            val on = v.tag == vehicle
            mark(v, on, v.tag as String, if (on && auto) "#2E7D32" else "#1565C0")
            if (on && auto) { v.text = "✓ ${v.tag}\n(auto)"; v.contentDescription = "${v.tag}, selected automatically from the obdx logger" }
        }
        autoNote.visibility = if (loggerCar == null) View.GONE else View.VISIBLE
        val logs = if (loggerCar == ScreenRules.OTHER && otherName.isNotBlank()) otherName else loggerCar // what to call the logger's car
        autoNote.text = when {
            loggerCar == null -> ""
            auto -> "Auto: the obdx logger is recording the $logs. Tap another car to choose it yourself."
            else -> "You chose the $vehicle; the logger is recording the $logs. Tap the $loggerCar to go back to auto."
        }
    }

    /** Takes the obdx logger's car, unless the driver chose another one since it last changed. Called by [render]; changes no screen but the chips. */
    private fun autoSelect() {
        val st = OdoSource.status(this)
        loggerCar = ScreenRules.autoCar(st, vehicles)
        val id = if (loggerCar != null) st!!.vehicle else ""
        if (id != loggerCarId) { loggerCarId = id; overridden = false } // another car (or none): start over
        val car = loggerCar
        val named = if (car == ScreenRules.OTHER) st!!.carName else otherName
        val renamed = car == ScreenRules.OTHER && named != otherName // another unlisted car, or its name arrived
        if (car == ScreenRules.OTHER) otherName = named
        if (car != null && !overridden && (vehicle != car || renamed)) applyVehicle(car)
        paintVehicles()
    }

    private fun applyVehicle(name: String) {
        vehicle = name
        getPreferences(MODE_PRIVATE).edit().putString("vehicle", name).apply()
        app.setVehicle(ScreenRules.shiftCar(name, otherName))
    }

    /** The driver chose a car: remembered, and applied to the open shift (a shift is one car). A car other than the logger's is an override. */
    private fun pickVehicle(name: String) {
        overridden = loggerCar != null && name != loggerCar
        if (name == ScreenRules.OTHER && loggerCar != ScreenRules.OTHER) otherName = "" // no logger name for a car the logger is not recording
        applyVehicle(name)
        paintVehicles(); render()
    }

    /** Why the logger cannot give an odometer for the chosen car, or null when it can be asked. */
    private fun whyNoOdo(): String? = ScreenRules.whyNoOdo(OdoSource.status(this), vehicle, vehicles)

    /** The logger's guess for the chosen car, or null: none yet, or it belongs to another car. */
    private fun estimateForCar(): Estimate? {
        val want = ScreenRules.loggerIdFor(vehicle, OdoSource.status(this), vehicles) ?: return null // Other: the car being recorded now
        return OdoSource.estimate(this)?.takeIf { it.vehicle == want }
    }

    private fun fillEstimate(e: Estimate) {
        setting = true; odoBox.setText(fmtOdo(Math.round(e.miles).toDouble())); setting = false
        waitingOdo = false
        showOdoStatus(ScreenRules.estimateText(e) { clock.format(Date(it)) })
        if (cursor in fields.indices && fields[cursor] == F.ODO) armSilence(2500)
    }

    private fun fmtOdo(v: Double) = ScreenRules.fmtOdo(v)

    /** The number in a box, or NaN when it is empty or not a number (a blank stays blank). */
    private fun odoValue(): Double = ScreenRules.parseOdo(odoBox.text.toString())

    /** "H:mm" or "HHmm" on the day of [day]; a time more than a minute ahead of now is taken as yesterday's. Null: not a time. */
    private fun parseTime(text: String, day: Long): Long? = ScreenRules.parseTime(text, day)

    private fun strings(json: String): List<String> { val a = org.json.JSONArray(json); return List(a.length()) { a.getString(it) } }

    private fun showOdoStatus(t: String) { odoStatus.text = t; odoStatus.setTextColor(INFO); odoStatus.setTypeface(null, Typeface.NORMAL) }

    /** A notice the driver must act on (no odometer arrived and none can be guessed: type it): orange and bold, not the grey of the other status lines. */
    private fun showOdoNotice(t: String) { odoStatus.text = t; odoStatus.setTextColor(NOTICE); odoStatus.setTypeface(null, Typeface.BOLD) }

    private fun hideKeyboard() {
        currentFocus?.let { getSystemService(android.view.inputmethod.InputMethodManager::class.java).hideSoftInputFromWindow(it.windowToken, 0); it.clearFocus() }
    }

    private fun fillOdo(r: OdoReading) {
        setting = true; odoBox.setText(fmtOdo(r.miles)); setting = false
        waitingOdo = false
        showOdoStatus("From the logger, read ${clock.format(Date(r.atMs))}. Change it if it is wrong.")
        if (cursor in fields.indices && fields[cursor] == F.ODO) armSilence(2500) // a good value just arrived: do not wait long
    }

    private fun paintChips() {
        for ((grid, pick) in listOf(kindGrid to kindPick, reasonGrid to reasonPick)) for (i in 0 until grid.childCount) {
            val b = grid.getChildAt(i) as Button
            mark(b, b.tag == pick, label(b.tag as String), "#2E7D32")
        }
    }

    private fun fieldsFor(action: String): List<F> = ScreenRules.fieldsFor(action)

    /** An action was tapped: open the review panel with the time of the tap, and start getting the odometer and a position. */
    private fun startDraft(action: String) {
        if (draft != null) return
        val now = System.currentTimeMillis()
        val fix = Gps.lastFix(this)
        setting = true
        timeBox.setText(clock.format(Date(now))); odoBox.setText(""); vendorBox.setText(""); payBox.setText(""); expenseBox.setText(""); noteBox.setText("")
        setting = false
        setLoggerOdo.isChecked = false // never carried over: setting the logger's odometer is chosen each time
        odoEdited = false; timeEdited = false; kindPick = null; reasonPick = null; paintChips()
        val r = OdoSource.read(this)
        val fresh = r?.takeIf { ScreenRules.isFresh(it.ageMs) }
        val why = if (fresh == null) whyNoOdo() else null
        val asked = fresh == null && why == null && OdoSource.requestRead(this)
        draft = Draft(action, now, fix?.latitude ?: Double.NaN, fix?.longitude ?: Double.NaN, asked)
        waitingOdo = asked
        when {
            fresh != null -> fillOdo(fresh)
            asked -> showOdoStatus("Reading the odometer…  (type it if you do not want to wait)")
            else -> {
                val est = estimateForCar()
                if (est != null) fillEstimate(est)
                else showOdoNotice(ScreenRules.noOdoMessage(why))
            }
        }
        if (fix == null) Gps.current(this) { f -> draft?.let { if (it.lat.isNaN()) { it.lat = f.latitude; it.lon = f.longitude } } }
        fields = fieldsFor(action)
        rows.forEach { (f, v) -> v.visibility = if (f in fields) View.VISIBLE else View.GONE }
        panelTitle.text = label(action)
        panel.visibility = View.VISIBLE; actions.visibility = View.GONE; undoBar.visibility = View.GONE
        panel.requestFocus()
        if (waitingOdo) { ui.removeCallbacks(pollOdo); ui.postDelayed(pollOdo, 1000) }
        startWalk()
    }

    /** While the draft waits for its read: take a reading made after the tap, unless the driver typed one; give up after 25 s. */
    private fun checkDraftOdo() {
        val d = draft ?: return
        if (!waitingOdo) return
        val r = OdoSource.read(this)
        when {
            r != null && ScreenRules.answersTap(r.atMs, d.tapMs) -> fillOdo(r)
            ScreenRules.waitExpired(System.currentTimeMillis(), d.tapMs) -> {
                waitingOdo = false
                val est = estimateForCar()
                if (est != null && !odoEdited) fillEstimate(est) else showOdoNotice("No odometer reading arrived: type one, or save without")
            }
        }
    }

    // ---- voice: the microphone walks the fields of the open draft ----

    private fun paintVoice() { voiceBtn.text = if (voiceOn) "🎤 Voice on" else "Voice off" }

    private fun setVoice(on: Boolean) {
        voiceOn = on; getPreferences(MODE_PRIVATE).edit().putBoolean("voice", on).apply(); paintVoice()
        if (draft == null) return
        if (on) startWalk() else stopWalk()
    }

    private fun highlight(f: F?) = rows.forEach { (k, v) -> v.setBackgroundColor(if (k == f) Color.parseColor("#E8F5E9") else Color.TRANSPARENT) }

    private fun startWalk() {
        stopWalk()
        if (!voiceOn || draft == null) return
        if (!speech.available) { voiceStatus.text = "Speech recognition is not available on this phone"; return }
        if (checkSelfPermission(Manifest.permission.RECORD_AUDIO) != android.content.pm.PackageManager.PERMISSION_GRANTED) {
            requestPermissions(arrayOf(Manifest.permission.RECORD_AUDIO), 2); return
        }
        cursor = -1; advance()
    }

    private fun stopWalk() {
        ui.removeCallbacks(silence); speech.stop(); cursor = -1; retries = 0
        highlight(null); voiceStatus.text = ""; if (::skipBtn.isInitialized) skipBtn.visibility = View.GONE
    }

    override fun onRequestPermissionsResult(code: Int, perms: Array<out String>, results: IntArray) {
        if (code == 2) {
            if (results.firstOrNull() == android.content.pm.PackageManager.PERMISSION_GRANTED) startWalk()
            else { voiceStatus.text = "Microphone not allowed: type the values, or allow it in Settings"; }
        }
    }

    private fun prompt(f: F) = when (f) {
        F.TIME -> "Time: say a time, or \"skip\" to keep it"
        F.ODO -> "Odometer: say the miles, or \"skip\""
        F.VENDOR -> "Vendor: say the store, or \"skip\""
        F.PAY -> "Pay: say the amount, or \"skip\""
        F.EXP_KIND -> "Expense: toll, parking or other, or \"skip\""
        F.EXP_AMOUNT -> "Expense amount: say it, or \"skip\""
        F.REASON -> "Why was it canceled? Or \"skip\""
        F.NOTE -> "Note: say it, or \"skip\""
    }

    private fun hasValue(f: F) = when (f) {
        F.TIME -> true
        F.ODO -> odoBox.text.isNotBlank()
        F.VENDOR -> vendorBox.text.isNotBlank()
        F.PAY -> payBox.text.isNotBlank()
        F.EXP_KIND -> kindPick != null
        F.EXP_AMOUNT -> expenseBox.text.isNotBlank()
        F.REASON -> reasonPick != null
        F.NOTE -> noteBox.text.isNotBlank()
    }

    /** A field with a value is accepted after 3 s of quiet; an empty one is given 7 s. */
    private fun armSilence(ms: Long) { ui.removeCallbacks(silence); ui.postDelayed(silence, ms) }

    private fun advance() {
        if (draft == null) return
        ui.removeCallbacks(silence); speech.stop(); retries = 0
        cursor++
        if (cursor >= fields.size) { finishWalk(); return }
        listenField()
    }

    private fun listenField() {
        val f = fields[cursor]
        highlight(f); skipBtn.visibility = View.VISIBLE
        voiceStatus.text = "🎤 " + prompt(f)
        armSilence(if (hasValue(f)) 3000 else 7000)
        speech.listen(if (f == F.VENDOR) strings(app.vendors()).take(100) else emptyList())
    }

    /** After the last field: wait for "save" or "cancel", or the driver's tap. */
    private fun finishWalk() {
        cursor = fields.size; highlight(null); skipBtn.visibility = View.GONE
        voiceStatus.text = "🎤 All set: say \"save\" or \"cancel\", or tap"
        armSilence(8000); speech.listen(emptyList())
    }

    private fun onSilence() {
        if (draft == null) return
        if (cursor >= fields.size) { voiceStatus.text = "Voice paused. Tap Save when you are ready."; return }
        if (cursor in fields.indices && !hasValue(fields[cursor]) && retries < 1) { retries++; listenField(); return }
        advance()
    }

    /** What the recognizer heard (null: nothing understood) for the field being asked, or for the final save/cancel. */
    private fun heard(text: String?) {
        ui.removeCallbacks(silence)
        if (draft == null) return
        if (text == null) { onSilence(); return }
        when (Tripphone.parseCommand(text)) {
            "save" -> { saveDraft(); return }
            "cancel" -> { cancelDraft(); return }
        }
        if (cursor >= fields.size) { voiceStatus.text = "🎤 Say \"save\" or \"cancel\", or tap"; armSilence(8000); speech.listen(emptyList()); return }
        val f = fields[cursor]
        // Numbers, times and lists never contain a skip word, so "skip it", "okay", "default", "that's fine" all count there;
        // a vendor or a note must be exactly "skip".
        val skip = if (f == F.VENDOR || f == F.NOTE) Tripphone.parseCommand(text) == "skip" else Tripphone.parseSkip(text)
        if (skip) { advance(); return }
        if (Tripphone.parseCommand(text) == "clear") { clearField(f); advance(); return }
        if (applyHeard(f, text)) advance()
        else if (retries < 2) { retries++; voiceStatus.text = "🎤 Did not understand \"$text\". " + prompt(f); armSilence(7000); speech.listen(if (f == F.VENDOR) strings(app.vendors()).take(100) else emptyList()) }
        else advance()
    }

    /** The recognizer itself failed (no language pack, no network for it, busy): say so and stop the walk, so it does not skip every field. */
    private fun failed(code: Int) {
        stopWalk(); speech.close()
        voiceStatus.text = "Voice stopped (speech error $code): type the values, or tap Voice to try again"
    }

    private fun clearField(f: F) {
        setting = true
        when (f) {
            F.ODO -> { odoBox.setText(""); odoEdited = true; waitingOdo = false; showOdoStatus("Odometer left blank") }
            F.VENDOR -> vendorBox.setText("")
            F.PAY -> payBox.setText("")
            F.EXP_KIND -> kindPick = null
            F.EXP_AMOUNT -> expenseBox.setText("")
            F.REASON -> reasonPick = null
            F.NOTE -> noteBox.setText("")
            F.TIME -> {}
        }
        setting = false; paintChips()
    }

    private fun centsText(c: Long) = ScreenRules.centsText(c)

    /** Puts what was heard into the field; false when it could not be read as that kind of value. */
    private fun applyHeard(f: F, text: String): Boolean {
        setting = true
        try {
            when (f) {
                F.TIME -> {
                    val t = Tripphone.parseTimeOfDay(text)
                    if (t.isEmpty()) return false
                    timeBox.setText(if (t == "now") clock.format(Date()) else t); timeEdited = true
                }
                F.ODO -> {
                    val v = Tripphone.parseOdometer(text)
                    if (v.isNaN()) return false
                    odoBox.setText(fmtOdo(v)); odoEdited = true; waitingOdo = false; showOdoStatus("Odometer said")
                }
                F.VENDOR -> vendorBox.setText(app.matchVendor(text), false)
                F.PAY -> { val c = Tripphone.parseMoney(text); if (c < 0) return false; payBox.setText(centsText(c)) }
                F.EXP_KIND -> { val k = Tripphone.matchChoice(text, Tripphone.expenseKinds()); if (k.isEmpty()) return false; kindPick = k }
                F.EXP_AMOUNT -> { val c = Tripphone.parseMoney(text); if (c < 0) return false; expenseBox.setText(centsText(c)) }
                F.REASON -> {
                    val r = Tripphone.matchChoice(text, Tripphone.reasons())
                    if (r.isEmpty()) { reasonPick = "other"; noteBox.setText((noteBox.text.toString() + " " + text).trim()) } else reasonPick = r
                }
                F.NOTE -> noteBox.setText((noteBox.text.toString() + " " + text).trim())
            }
            return true
        } finally { setting = false; paintChips() }
    }

    private fun closePanel() {
        stopWalk(); speech.close(); hideKeyboard(); draft = null; waitingOdo = false; ui.removeCallbacks(pollOdo)
        panel.visibility = View.GONE; actions.visibility = View.VISIBLE
    }

    private fun cancelDraft() { closePanel(); render() }

    /** Scroll so the focused field and the next visible row (or Cancel and Skip after the last one) are both on screen; if they do not fit together, the field wins. */
    private fun revealWithNext(field: View) {
        val reveal = Runnable {
            var row: View = field
            while (row.parent != null && row.parent !== fieldsCol) row = row.parent as? View ?: return@Runnable
            if (row.parent !== fieldsCol) return@Runnable
            val i = fieldsCol.indexOfChild(row)
            var next: View? = null
            for (j in i + 1 until fieldsCol.childCount) if (fieldsCol.getChildAt(j).visibility == View.VISIBLE) { next = fieldsCol.getChildAt(j); break }
            val pad = (8 * resources.displayMetrics.density).toInt()
            val top = panel.top + fieldsBody.top + row.top - pad
            val bottom = if (next != null) panel.top + fieldsBody.top + next.bottom + pad else panel.top + btnRow.bottom + pad // after the last field: Cancel and Skip
            val shown = scroll.height - scroll.paddingBottom
            val y = when {
                bottom - top > shown || top < scroll.scrollY -> top
                bottom > scroll.scrollY + shown -> bottom - shown
                else -> return@Runnable
            }
            scroll.smoothScrollTo(0, maxOf(0, y))
        }
        scroll.post(reveal)
        scroll.postDelayed(reveal, 300) // again once the keyboard has finished opening
    }

    private fun cents(t: EditText) = ScreenRules.cents(t.text.toString())

    /** The driver confirmed: write the entry as shown (a blank odometer stays blank; typed values are stored as typed). */
    /** Says why a save did not happen, in red in the panel (a toast is gone before it is read), and puts the cursor on the field to fix. */
    private fun fail(why: String, field: View) {
        panelError.text = why; panelError.visibility = View.VISIBLE
        field.requestFocus(); revealWithNext(panelError)
        panelError.announceForAccessibility(why)
    }

    private fun saveDraft() {
        val d = draft ?: return
        val at = if (timeEdited) parseTime(timeBox.text.toString(), d.tapMs) else d.tapMs
        panelError.visibility = View.GONE
        if (at == null) { fail("Not saved: the time is not understood. Type it like 14:05.", timeBox); return }
        val odo = odoValue()
        lastOdo?.let { if (!odo.isNaN() && odo < it) Toast.makeText(this, "Odometer is lower than the last reading (${fmtOdo(it)}); saved as shown", Toast.LENGTH_LONG).show() }
        if (d.lat.isNaN()) Gps.lastFix(this)?.let { d.lat = it.latitude; d.lon = it.longitude }
        val j = JSONObject().put("action", d.action).put("carrier", carrier).put("vehicle", ScreenRules.shiftCar(vehicle, otherName)).put("vendor", vendorBox.text.toString()).put("at_ms", at)
            .put("note", noteBox.text.toString())
        if (!odo.isNaN()) j.put("odometer", odo)
        if (!d.lat.isNaN()) j.put("lat", d.lat).put("lon", d.lon)
        if (F.PAY in fields) j.put("pay_cents", cents(payBox))
        if (F.EXP_AMOUNT in fields && cents(expenseBox) > 0) j.put("expense_cents", cents(expenseBox)).put("expense_kind", kindPick ?: "")
        if (F.REASON in fields && reasonPick != null) j.put("reason", reasonPick)
        // Only when the box is ticked: the number becomes the obdx logger's odometer (its new anchor). Checked before anything is saved,
        // so a refusal leaves the panel open.
        if (setLoggerOdo.isChecked && F.ODO in fields) {
            val st = OdoSource.status(this)
            val why = when {
                odo.isNaN() -> "the odometer is empty"
                st == null || !st.recording || st.simulated -> "the obdx logger is not recording a real car"
                st.vehicle != ScreenRules.loggerIdFor(vehicle, st, vehicles) -> "the logger is recording another car than $vehicle"
                !OdoSource.setOdometer(this, odo) -> "the logger refused it"
                else -> null
            }
            if (why != null) { fail("Not saved: the box to set the logger's odometer is ticked, but $why. Untick it to save here only.", setLoggerOdo); return }
        }
        val id = app.logJSON(j.toString())
        if (d.lat.isNaN()) Gps.current(this) { app.setLocation(id, it.latitude, it.longitude); render() }
        undoId = id
        undoText.text = "Saved ${label(d.action)} ${clock.format(Date(at))}"
        closePanel()
        undoBar.visibility = View.VISIBLE
        ui.removeCallbacks(hideUndo); ui.postDelayed(hideUndo, 6000)
        // Sync once the Undo bar has gone, so an entry that is taken back is not published first. (Undo still works after: it
        // is a delete, and syncs like one.)
        ui.removeCallbacks(syncAfterSave); ui.postDelayed(syncAfterSave, 6500)
        refreshVendors()
        render()
    }

    private fun refreshVendors() {
        val a = org.json.JSONArray(app.vendors())
        vendorBox.setAdapter(ArrayAdapter(this, android.R.layout.simple_dropdown_item_1line, List(a.length()) { a.getString(it) }))
    }

    private fun undo() {
        undoId?.let { app.undo(it) }
        ui.removeCallbacks(hideUndo); hideUndo.run(); render()
    }

    /** End shift asks for the end odometer (the live reading, else the logger's estimate for this car, else blank) and what the whole shift paid. */
    private fun endShift() {
        val live = OdoSource.read(this)?.takeIf { it.ageMs <= OdoSource.MAX_AGE_MS }
        val est = if (live == null) estimateForCar() else null
        val typeNum = InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_DECIMAL
        val odo = EditText(this).apply { hint = "Odometer (miles)"; inputType = typeNum; textSize = 28f; setSelectAllOnFocus(true)
            (live?.miles ?: est?.miles)?.let { setText(fmtOdo(Math.round(it).toDouble())) } }
        val pay = EditText(this).apply { hint = "Shift pay $ (optional)"; inputType = typeNum; textSize = 28f; setSelectAllOnFocus(true) }
        val note = TextView(this).apply { textSize = 16f; setTextColor(INFO)
            text = when { live != null -> "Odometer read from the car just now"; est != null -> ScreenRules.estimateText(est) { clock.format(Date(it)) }; else -> "No odometer from the logger: type it, or leave it blank" } }
        val err = TextView(this).apply { textSize = 17f; setTypeface(typeface, Typeface.BOLD); setTextColor(ERROR); visibility = View.GONE }
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; val d = resources.displayMetrics.density; setPadding((20 * d).toInt(), (8 * d).toInt(), (20 * d).toInt(), 0)
            addView(odo); addView(note); addView(pay); addView(err) }
        val dlg = AlertDialog.Builder(this).setTitle("End shift").setView(box)
            .setPositiveButton("End shift", null).setNegativeButton("Cancel", null).show()
        // Set after show() so a mistake keeps the dialog open, with the reason in red, instead of closing it.
        dlg.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener {
            val o = odo.text.toString().replace(",", "").trim(); val p = pay.text.toString().replace(",", "").trim().removePrefix("$")
            val bad = when {
                o.isNotEmpty() && o.toDoubleOrNull() == null -> "Not ended: the odometer is not a number." to odo
                p.isNotEmpty() && (p.toDoubleOrNull() == null || p.toDouble() < 0) -> "Not ended: the pay is not an amount like 42.96." to pay
                else -> null
            }
            if (bad != null) { err.text = bad.first; err.visibility = View.VISIBLE; bad.second.requestFocus(); err.announceForAccessibility(bad.first); return@setOnClickListener }
            app.endShift(o.toDoubleOrNull() ?: Double.NaN, ScreenRules.cents(p))
            dlg.dismiss(); render()
        }
    }

    private fun ask(title: String, initial: String, type: Int, ok: (String) -> Unit) {
        val box = EditText(this).apply { inputType = type; setText(initial) }
        AlertDialog.Builder(this).setTitle(title).setView(box)
            .setPositiveButton("OK") { _, _ -> ok(box.text.toString().trim()) }
            .setNegativeButton("Cancel", null).show()
    }

    private fun edit(e: JSONObject) {
        val pay = EditText(this).apply { hint = "Pay $"; inputType = InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_DECIMAL
            if (e.getInt("pay_cents") > 0) setText(ScreenRules.centsText(e.getInt("pay_cents").toLong())) }
        val exp = EditText(this).apply { hint = "Expense $"; inputType = InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_DECIMAL
            if (e.getInt("expense_cents") > 0) setText(ScreenRules.centsText(e.getInt("expense_cents").toLong())) }
        val note = EditText(this).apply { hint = "Note"; setText(e.optString("note")) }
        val vend = AutoCompleteTextView(this).apply { hint = "Vendor"; threshold = 1; setSingleLine(); setText(e.optString("vendor"))
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_WORDS
            val a = org.json.JSONArray(app.vendors()); setAdapter(ArrayAdapter(this@MainActivity, android.R.layout.simple_dropdown_item_1line, List(a.length()) { a.getString(it) })) }
        val odo = EditText(this).apply { hint = "Odometer"; textSize = 28f; inputType = InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_DECIMAL
            if (!e.isNull("odometer")) setText(fmtOdo(e.getDouble("odometer"))) }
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
                    val t = parseTime(time.text.toString(), e.getLong("at_ms"))
                    if (t == null) Toast.makeText(this, "Not saved: the time is not understood. Type it like 14:05.", Toast.LENGTH_LONG).show() else app.setTime(id, t)
                }
                render()
            }
            .setNeutralButton("Delete") { _, _ -> app.undo(e.getString("id")); render() }
            .setNegativeButton("Cancel", null).show()
    }

    /** Looks up where the phone is now, at most every 30 s and never two at once; shown small at the bottom. */
    private fun refreshAddress() {
        if (!Gps.allowed(this)) { addressLine.text = "Location off: no address"; return }
        if (addressBusy || System.currentTimeMillis() - addressAt < 30_000) return
        addressBusy = true
        Gps.current(this) { fix ->
            Gps.address(this, fix) { a ->
                addressBusy = false; addressAt = System.currentTimeMillis()
                addressLine.text = a ?: "Address unavailable (no network?)"
            }
        }
        ui.postDelayed({ addressBusy = false }, 15_000) // a fix that never comes must not stop later lookups
    }

    private fun render() {
        refreshAddress()
        autoSelect()
        val s = JSONObject(app.state())
        if (carrier.isEmpty()) carrier = s.optString("carrier")
        // The open shift's car decides the chip: its own, or Other (with the shift's name for the car) when no chip has that name.
        ScreenRules.chipFor(s.optString("vehicle"), vehicles)?.let { chip ->
            val name = if (chip == ScreenRules.OTHER && s.optString("vehicle") != ScreenRules.OTHER) s.optString("vehicle") else otherName
            if (chip != vehicle || name != otherName) { vehicle = chip; otherName = name; paintVehicles() }
        }
        paintCarriers()
        val shift = s.optJSONObject("shift")
        // One line, used twice (the top, and under the panel's buttons): time, miles, pay, pickups and deliveries.
        val line = if (shift == null) null else {
            val mins = (System.currentTimeMillis() - shift.getLong("started_ms")) / 60000
            val miles = if (s.isNull("miles")) "" else " · %.1f mi".format(s.getDouble("miles"))
            val pay = if (s.getInt("pay_cents") > 0) " · $%.2f".format(s.getInt("pay_cents") / 100.0) else ""
            val all = s.getJSONArray("entries")
            val count = { action: String -> (0 until all.length()).count { all.getJSONObject(it).getString("action") == action } }
            "${mins / 60}h${"%02d".format(mins % 60)}$miles$pay · P${count("pickup")} D${count("delivery")}"
        }
        panelSummary.text = line ?: "No shift yet"
        val warn = ScreenRules.openShiftsWarning(s.optInt("open_shifts"))
        summary.text = (line ?: "No shift open: pick an action to start") + (if (warn.isEmpty()) "" else "\n$warn")
        lastOdo = if (s.isNull("last_odo")) null else s.getDouble("last_odo")
        list.removeAllViews()
        val es = s.getJSONArray("entries")
        for (i in 0 until es.length()) {
            val e = es.getJSONObject(i)
            val odoTxt = if (e.isNull("odometer")) "—" else "%,.0f".format(e.getDouble("odometer"))
            val moneyTxt = (if (e.getInt("pay_cents") > 0) "  $%.2f".format(e.getInt("pay_cents") / 100.0) else "") +
                (if (e.getInt("expense_cents") > 0) "  ${e.optString("expense_kind", "exp")} $%.2f".format(e.getInt("expense_cents") / 100.0) else "")
            list.addView(TextView(this).apply {
                // time, odometer, carrier, action, vendor, money, notes
                text = "${clock.format(Date(e.getLong("at_ms")))}  $odoTxt  ${ScreenRules.withCarrier(e.optString("carrier_abbrev"), e.getString("abbrev"))}" +
                    (if (e.optString("reason").isNotEmpty()) " (${e.getString("reason")})" else "") +
                    (if (e.optString("vendor").isNotEmpty()) "  ·  ${e.getString("vendor")}" else "") + moneyTxt +
                    (if (e.optString("note").isNotEmpty()) "  ✎ ${e.getString("note")}" else "") + Sync.lineEnd(e)
                textSize = 17f; setPadding(8, 16, 8, 16)
                setOnClickListener { edit(e) }
            })
        }
    }
}
