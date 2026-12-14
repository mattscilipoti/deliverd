// MainActivity.kt: the logger's one screen for now: ask for the permissions, start and stop the
// recorder service, and show the recorder's state, latest readings and log. It is a spike screen (plain
// views, refreshed once a second), not the health app.
package obdx.logger

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import android.provider.Settings
import android.view.ViewGroup
import android.view.WindowInsets
import android.widget.Button
import android.app.AlertDialog
import android.text.InputType
import android.widget.CheckBox
import android.widget.CompoundButton
import android.widget.EditText
import android.widget.AdapterView
import android.widget.ArrayAdapter
import android.widget.LinearLayout
import android.widget.PopupMenu
import android.widget.Spinner
import android.widget.ScrollView
import android.widget.TextView
import org.json.JSONObject

class MainActivity : Activity() {
    // "Simulate car" is a setting in the menu: kept in the screen's preferences, cleared whenever the recorder stops (so a simulated
    // run is always ticked on purpose).
    private var simulateOn: Boolean
        get() = AppSettings.of(this).simulate
        set(v) { AppSettings.of(this).simulate = v }
    private lateinit var bgWarning: TextView // shown when Android may stop the recorder in the background
    private lateinit var odoLine: TextView // the newest odometer known for the car: read, typed or estimated
    private var odoJson: JSONObject? = null
    private var odoFolder = ""
    private var odoFetchedAt = 0L
    @Volatile private var odoFetching = false
    private lateinit var odoButton: Button // shown only when the odometer has to be typed
    private var odoTyped = false // typed during this run
    private lateinit var banner: TextView
    private lateinit var carBar: TextView // which car the recorder is for: its name, big, in a colour of its own
    private lateinit var stateBar: TextView
    private lateinit var waitLine: TextView // when the recorder will look again, while it is searching
    private lateinit var lookNow: Button
    private lateinit var titleDot: TextView // a dot beside the title: the auto-start state at a glance
    private lateinit var autoDot: TextView
    private lateinit var autoLine: TextView
    private lateinit var autoCheck: CheckBox
    private lateinit var autoListener: CompoundButton.OnCheckedChangeListener
    private lateinit var toggle: Button
    private var starting = false // Start was pressed and the recorder is not up yet
    // The Vehicle list: Auto (read the VIN), the vehicles added by hand, and "add a vehicle". Keys are "auto", the garage id (manual-N) or "add".
    private val vehicleIds = mutableListOf<String>()
    private val vehicleNames = mutableListOf<String>()
    private val vehicleTitles = mutableMapOf<String, String>() // key -> the vehicle's own name (no suffix)
    private val manualIds = mutableSetOf<String>()
    private val vehicleYears = mutableMapOf<String, Int>() // vehicle id -> its model year (0: not known), for the same
    private val vehicleDialects = mutableMapOf<String, String>() // vehicle id -> its OBD_dialect id (blank in the garage means generic), for "how verified" before a start
    private lateinit var manualLine: TextView // says plainly that a hand-added vehicle is started and stopped by the person
    private var wasRunning = false
    private lateinit var report: TextView
    @Volatile private var checking = false
    private val ui = Handler(Looper.getMainLooper())
    private val tick = object : Runnable {
        override fun run() {
            render()
            ui.postDelayed(this, 1000)
        }
    }

    private fun dp(n: Int) = (n * resources.displayMetrics.density).toInt() // sizes in dp, so they scale with the screen
    private var details = false      // the longer explanation under the state bar is open (tap the bar)
    private var autoDetails = false  // the longer auto-start explanation is open (tap the line)

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(dp(16), dp(8), dp(16), dp(8)) }
        // Android 15+ draws apps edge to edge (under the status bar, the camera cutout and the gesture bar):
        // keep the content clear of them, or the top row hides behind the bar.
        col.setOnApplyWindowInsetsListener { v, insets ->
            val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
            v.setPadding(dp(16) + bars.left, dp(8) + bars.top, dp(16) + bars.right, dp(8) + bars.bottom)
            WindowInsets.CONSUMED
        }
        val titleRow = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = android.view.Gravity.CENTER_VERTICAL }
        titleRow.addView(TextView(this).apply { text = "obdx logger"; textSize = 20f })
        titleDot = TextView(this).apply { text = "  ●"; textSize = 22f; importantForAccessibility = android.view.View.IMPORTANT_FOR_ACCESSIBILITY_NO } // colour only: the lines say the same in words
        titleRow.addView(titleDot)
        titleRow.addView(android.view.View(this), LinearLayout.LayoutParams(0, 1, 1f)) // pushes the menu to the right
        // The rarely used things (simulate car, check car, background use) are in this menu.
        val menu = TextView(this).apply { text = "☰"; contentDescription = "Menu"; textSize = 28f; gravity = android.view.Gravity.CENTER; minWidth = dp(48); minHeight = dp(48); setOnClickListener { showMenu(it) } }
        titleRow.addView(menu)
        col.addView(titleRow)
        // The title and the Start/Stop row stay on screen; everything between them scrolls (a small screen or a large font no longer hides the buttons).
        val body = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        col.addView(ScrollView(this).apply { addView(body) }, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        // Android may stop a recorder it does not know is allowed to run in the background: say so, loudly, and make it tappable.
        bgWarning = TextView(this).apply {
            text = "BACKGROUND USE IS NOT ALLOWED: Android may stop the recording when the screen is off or the phone is idle. Tap here to allow it."
            setBackgroundColor(0xFFBF360C.toInt()); setTextColor(0xFFFFFFFF.toInt())
            textSize = 15f; setPadding(dp(16), dp(14), dp(16), dp(14)); visibility = android.view.View.GONE
            setOnClickListener { batteryExemption() }
        }
        body.addView(bgWarning, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = dp(4); bottomMargin = dp(4) })
        carBar = TextView(this).apply {
            textSize = 20f; typeface = android.graphics.Typeface.DEFAULT_BOLD; gravity = android.view.Gravity.CENTER
            setTextColor(0xFFFFFFFF.toInt()); setPadding(dp(16), dp(16), dp(16), dp(16)); minHeight = dp(48)
            setOnClickListener { chooseVehicle() }
        }
        body.addView(carBar, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { bottomMargin = dp(4) })
        // Right under the vehicle bar, where it applies: a vehicle chosen by hand is started and stopped by the person only.
        manualLine = TextView(this).apply { textSize = 14f; setTextColor(0xFFFFB74D.toInt()); setPadding(dp(4), dp(4), dp(4), dp(8)); visibility = android.view.View.GONE
            text = "CHOSEN BY HAND: press Start when you set off and Stop when you finish. Nothing starts or stops it by itself, not even the adapter. Choose Auto to have the VIN read and the recorder start by itself." }
        body.addView(manualLine)
        // The big bar says, in one glance, whether anything is being recorded: grey off, amber on and waiting for the
        // car, green recording (with how long), red when the last start failed.
        stateBar = TextView(this).apply {
            textSize = 22f; typeface = android.graphics.Typeface.DEFAULT_BOLD; gravity = android.view.Gravity.CENTER
            setPadding(dp(16), dp(28), dp(16), dp(28))
        }
        stateBar.setOnClickListener { details = !details }
        body.addView(stateBar, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        waitLine = TextView(this).apply { textSize = 15f; setTextColor(textPrimary()); setPadding(dp(4), dp(6), dp(4), dp(12)); visibility = android.view.View.GONE
            setOnClickListener { details = !details } }
        body.addView(waitLine)
        // Red banner while the simulated car is running, so simulated data is never mistaken for the real car's.
        banner = TextView(this).apply {
            text = "SIMULATED CAR: not the real car, data goes to the separate simulated database"
            setBackgroundColor(0xFFC62828.toInt()); setTextColor(0xFFFFFFFF.toInt())
            textSize = 16f; setPadding(dp(16), dp(12), dp(16), dp(12)); visibility = android.view.View.GONE
        }
        body.addView(banner)
        fun button(label: String, f: () -> Unit) = Button(this).apply { text = label; minHeight = dp(48); setOnClickListener { f() } }
        val row = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
        // One button: Start when nothing runs, Stop when it does (or is starting).
        toggle = button("Start recording") {
            if (AppState.engine != null || starting) stopRecording() else start()
        }
        row.addView(toggle, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 2f))
        lookNow = button("Look now") { LookSoon.now("you pressed Look now", force = true) }
        row.addView(lookNow)
        row.addView(button("Mark") { AppState.engine?.mark("mark from the phone") })
        odoLine = TextView(this).apply { textSize = 15f; setTextColor(textPrimary()); setPadding(dp(4), dp(14), dp(4), dp(10)) }
        body.addView(odoLine)
        // Shown only when the recorder cannot read this car's odometer (see showOdometer).
        odoButton = button("Type odometer (from the dash)") { typeOdometer() }.apply { visibility = android.view.View.GONE }
        body.addView(odoButton)
        // Which vehicle the recorder is for: Auto reads the VIN (the only way anything starts by itself); a vehicle added by hand is chosen here.
        loadVehicles()
        // Auto start: a dot and a line say which state it is in (the box only turns it on or off).
        val autoRow = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = android.view.Gravity.CENTER_VERTICAL }
        autoDot = TextView(this).apply { text = "●"; textSize = 26f; setPadding(dp(0), dp(0), dp(12), dp(0)); importantForAccessibility = android.view.View.IMPORTANT_FOR_ACCESSIBILITY_NO }
        autoRow.addView(autoDot)
        autoCheck = autoBox()
        autoRow.addView(autoCheck)
        body.addView(autoRow)
        autoLine = TextView(this).apply { textSize = 14f; setTextColor(textPrimary()); setPadding(dp(0), dp(0), dp(0), dp(8)); setOnClickListener { autoDetails = !autoDetails } }
        body.addView(autoLine)
        report = TextView(this).apply { textSize = 12f; setTextColor(textPrimary()); typeface = android.graphics.Typeface.MONOSPACE; setTextIsSelectable(true); visibility = android.view.View.GONE }
        body.addView(report)
        col.addView(row) // Start / Stop, Look now and Mark: always at the bottom
        // The footer: which build this is, so a phone that is behind the code is seen at a glance (the same lines, longer, are on Diagnostics).
        col.addView(TextView(this).apply {
            textSize = 11f; setTextColor(textPrimary()); alpha = 0.7f; setPadding(dp(16), dp(4), dp(16), dp(4))
            text = "app built ${Clock.iso(BuildConfig.APP_BUILT)}  ·  core ${mobile.Mobile.build().substringBefore(", built")}"
        })
        setContentView(col)
    }

    // Start by itself when the adapter comes into range (AutoStart). The box is on when an adapter is chosen.
    private fun autoBox() = CheckBox(this).apply {
        text = "Start when the OBD adapter is in range"; setTextColor(textPrimary()); textSize = 16f; minHeight = dp(48)
        isChecked = AutoStart.enabled(this@MainActivity)
        autoListener = CompoundButton.OnCheckedChangeListener { b, on ->
            if (on) releaseHolds() // before Android's picker searches: an adapter this app is connected to does not advertise, so the picker would not list it
            if (on && !AutoStart.associated(this@MainActivity)) { // no saved adapter, or Android dropped the link: set it up (again)
                val missing = needed().filter { checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED }
                if (missing.isNotEmpty()) { requestPermissions(missing.toTypedArray(), 1); b.isChecked = false; return@OnCheckedChangeListener }
                AutoStart.enable(this@MainActivity) { err ->
                    if (err != null) { AppState.add("auto start: $err"); b.isChecked = false } else AppState.add("auto start on: ${AutoStart.address(this@MainActivity)}")
                }
            } else if (!on) { AutoStart.disable(this@MainActivity); AppState.add("auto start off") }
        }
        setOnCheckedChangeListener(autoListener)
    }

    // Rebuilds the Vehicle list from the garage: Auto first, then every vehicle (one with a VIN too: if its VIN will not read, choosing it
    // here starts it into its own folder without reading the VIN), then the entry that adds a vehicle that has no VIN.
    private fun loadVehicles() {
        vehicleIds.clear(); vehicleNames.clear(); vehicleTitles.clear(); manualIds.clear(); vehicleDialects.clear(); vehicleYears.clear()
        vehicleIds.add(RecorderService.AUTO); vehicleNames.add("Auto: read the VIN (starts by itself when auto start is on)")
        try {
            val g = org.json.JSONArray(mobile.Mobile.garage(filesDir.path))
            for (i in 0 until g.length()) {
                val v = g.getJSONObject(i)
                val title = v.optString("nickname").ifEmpty { v.getString("name") }
                vehicleIds.add(v.getString("id")); manualIds.add(v.getString("id")); vehicleTitles[v.getString("id")] = title
                vehicleDialects[v.getString("id")] = v.optString("dialect").ifEmpty { "generic-obd2" }
                vehicleYears[v.getString("id")] = v.optInt("year")
                vehicleNames.add(if (v.optBoolean("manual")) "$title  (no VIN: you start and stop it)" else "$title  (choose by hand: no VIN read)")
            }
        } catch (e: Exception) { AppState.add("vehicle list: $e") }
        vehicleIds.add(ADD_VEHICLE); vehicleNames.add("＋ Add a vehicle by hand…")
    }

    // The chosen vehicle: the saved key if it is still in the list (a saved choice from an older build, or a deleted vehicle, is not), else Auto.
    private fun selectedKey(): String {
        val k = AppSettings.of(this).vehicle.ifEmpty { RecorderService.AUTO }
        return if (k != ADD_VEHICLE && k in vehicleIds) k else RecorderService.AUTO
    }

    // The vehicle bar is the one place the vehicle is shown and changed: tap it (while nothing records) to choose Auto, a vehicle of the
    // garage, or to add one by hand. The choice is saved and the bar shows it at once.
    // While a run is on (or starting) the vehicle is fixed, but it may be the wrong one (a VIN that matched the wrong entry, a vehicle chosen by mistake).
    // Tapping the bar then offers to stop and choose again. Nothing recorded is moved or deleted: it stays in that vehicle's database.
    private fun wrongVehicle() {
        val folder = AppState.folder.ifEmpty { "its folder" }
        AlertDialog.Builder(this).setTitle("Wrong vehicle?")
            .setMessage("Stop recording and choose another vehicle?\n\nWhat was recorded so far stays in the database of ${AppState.carName.ifEmpty { "this vehicle" }} ($folder); nothing is moved or deleted.")
            .setPositiveButton("Stop and choose") { _, _ ->
                AppState.add("wrong vehicle: stopped by hand to choose another")
                stopRecording()
                chooseVehicle()
            }
            .setNegativeButton("Keep recording", null).show()
    }

    private fun chooseVehicle() {
        if (AppState.engine != null || starting) { wrongVehicle(); return }
        loadVehicles()
        val now = vehicleIds.indexOf(selectedKey()).coerceAtLeast(0)
        AlertDialog.Builder(this).setTitle("Vehicle")
            .setSingleChoiceItems(vehicleNames.toTypedArray(), now) { d, i ->
                d.dismiss()
                if (vehicleIds[i] == ADD_VEHICLE) addVehicleByHand()
                else AppSettings.of(this).vehicle = vehicleIds[i]
            }
            .setNegativeButton("Cancel", null).show()
    }

    // The vehicles already in the garage, as a line for the add dialog: one that is already there must not be added a second time.
    private fun existingNote(): String {
        val names = vehicleIds.indices.filter { vehicleIds[it] != RecorderService.AUTO && vehicleIds[it] != ADD_VEHICLE }.map { vehicleTitles[vehicleIds[it]] ?: vehicleIds[it] }
        return if (names.isEmpty()) "" else "\n\nAlready in the list: ${names.joinToString(", ")}. If the vehicle is one of these, pick it in the list instead of adding it again."
    }

    // For a vehicle that does not give its VIN: a name, the OBD_dialect that fits it and (optionally) its model year. It gets a database
    // folder of its own and is started and stopped by hand.
    private fun addVehicleByHand() {
        if (AppState.engine != null) { AppState.add("stop the recorder before adding a vehicle"); return }
        val dialects = mobile.Mobile.dialects().lines().filter { it.contains('\t') }.map { it.split('\t', limit = 2) }
        val name = EditText(this).apply { inputType = InputType.TYPE_CLASS_TEXT; hint = "name, for example: my Miata" }
        val year = EditText(this).apply { inputType = InputType.TYPE_CLASS_NUMBER; hint = "model year (optional)" }
        val which = Spinner(this).apply { adapter = ArrayAdapter(this@MainActivity, android.R.layout.simple_spinner_dropdown_item, dialects.map { it[1] }) }
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(dp(32), dp(16), dp(32), dp(0))
            addView(TextView(this@MainActivity).apply { text = "Only for a vehicle that has never given its VIN. A vehicle added by hand has no VIN, so nothing can tell the app it is there: you press Start and Stop yourself. It gets its own database folder." + existingNote() })
            addView(name); addView(TextView(this@MainActivity).apply { text = "Which OBD_dialect reads it?"; setPadding(dp(0), dp(16), dp(0), dp(0)) }); addView(which); addView(year) }
        AlertDialog.Builder(this).setTitle("Add a vehicle by hand").setView(box)
            .setPositiveButton("Add") { _, _ ->
                try {
                    val v = JSONObject(mobile.Mobile.addManual(filesDir.path, dialects[which.selectedItemPosition][0], name.text.toString(), year.text.toString().trim().toLongOrNull() ?: 0L))
                    AppSettings.of(this).vehicle = v.getString("id")
                    AppState.add("vehicle added by hand: ${v.getString("nickname")} (${v.getString("folder")})")
                } catch (e: Exception) { AppState.add("vehicle not added: ${e.message}") }
                loadVehicles()
            }
            .setNegativeButton("Cancel", null).show()
    }

    // The auto-start state, from the facts rather than from the box: grey off; red when Android dropped the adapter
    // link; blue armed and waiting for the adapter (or armed while this run was started by hand); green when the adapter
    // came into range and the recorder started by itself. The "Auto" car choice (the VIN) is said on the same line.
    private fun showAuto() {
        val on = AutoStart.enabled(this)
        val linked = on && AutoStart.associated(this)
        val e = AppState.engine
        fun at(ms: Long): String {
            val mins = ((System.currentTimeMillis() - ms) / 60000).coerceAtLeast(0)
            val ago = if (mins < 1) "just now" else if (mins < 120) "$mins min ago" else "${mins / 60} h ago"
            return "$ago, ${Clock.hm(ms)}"
        }
        val lastEvent = AutoStart.lastEvent(this)?.let { (kind, ms) -> "Last event: the adapter $kind at ${at(ms)}." }
            ?: AutoStart.armedAt(this).takeIf { it > 0 }?.let { "No event yet since it was armed at ${at(it)}." } ?: ""
        val (color, text) = when {
            !on -> 0xFFBDBDBDL to "AUTO START OFF: recording starts only when you press Start"
            !linked -> 0xFFEF5350L to "AUTO START LOST: Android no longer watches the adapter. Tick the box to choose the adapter again"
            e != null && AutoStart.startedByAdapter(this) -> 0xFF81C784L to "AUTO: the adapter came into range and the recorder started by itself; it stops when the adapter leaves"
            e != null -> 0xFF64B5F6L to "AUTO ARMED, but this run was started by hand, so it will not stop by itself"
            AppState.adapterInRange -> 0xFF81C784L to "AUTO: the adapter is in range, starting the recorder…"
            else -> 0xFF64B5F6L to "AUTO ARMED: waiting for the OBD adapter to come into range (the phone can be locked).\n" +
                "There is no timer or countdown here: Android watches for the adapter by itself and wakes this app when it appears or leaves. " +
                "How often it scans is Android's choice and is not shown. $lastEvent"
        }
        autoDot.setTextColor(color.toInt()); titleDot.setTextColor(color.toInt())
        val car = if (selectedKey() == RecorderService.AUTO) {
            if (AppState.vin.isNotEmpty()) "\nVehicle: identified by its VIN (${AppState.vin})"
            else "\nVehicle: will be identified by its VIN when recording starts"
        } else "\nA vehicle chosen from the list is not started by auto start (it reads the VIN, Auto only): you press Start."
        val full = text + car
        autoLine.text = if (autoDetails) full else full.lines().first() + "  (tap for more)"
        val want = linked
        if (autoCheck.isChecked != want) { autoCheck.setOnCheckedChangeListener(null); autoCheck.isChecked = want; autoCheck.setOnCheckedChangeListener(autoListener) }
    }

    override fun onResume() { super.onResume(); LookSoon.now("the app was opened"); ui.post(tick) }
    override fun onPause() { ui.removeCallbacks(tick); super.onPause() }

    // For a car whose odometer the recorder cannot read: the person types what the dash shows, and the recorder saves
    // it as a marker (the anchor that the distance driven since is added to). It is the person's reading, not a
    // recorded one.
    private fun typeOdometer() {
        val e = AppState.engine
        if (e == null) { AppState.add("start the recorder first: the odometer is saved with the car's database"); return }
        val input = EditText(this).apply { inputType = InputType.TYPE_CLASS_NUMBER; hint = "miles, as shown on the dash" }
        val dialog = AlertDialog.Builder(this).setTitle("Odometer now")
            .setView(input)
            .setPositiveButton("Save") { _, _ ->
                val miles = input.text.toString().trim().toLongOrNull()
                if (miles == null) { AppState.add("odometer not saved: not a number"); return@setPositiveButton }
                try { e.setOdometer(miles); odoTyped = true; odoFetchedAt = System.currentTimeMillis() - 8_000; // show it within 2 s
                     AppState.add("odometer typed: $miles mi (saved as a marker)") }
                catch (x: Exception) { AppState.add("odometer not saved: ${x.message}") }
            }
            .setNegativeButton("Cancel", null).create()
        // The cursor starts in the box with the keyboard up, so the person can type at once.
        input.requestFocus()
        dialog.window?.setSoftInputMode(android.view.WindowManager.LayoutParams.SOFT_INPUT_STATE_ALWAYS_VISIBLE)
        dialog.show()
    }

    private fun needed() = arrayOf(Manifest.permission.BLUETOOTH_SCAN, Manifest.permission.BLUETOOTH_CONNECT, Manifest.permission.POST_NOTIFICATIONS)

    private fun start() {
        val missing = needed().filter { checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED }
        if (missing.isNotEmpty()) { requestPermissions(missing.toTypedArray(), 1); return }
        if (AppState.engine != null) { AppState.add("already running; press Stop first to change the mode"); return }
        AppState.error = null
        AppState.needCar = ""
        AutoStart.release(this); AutoStart.setStartedByAdapter(this, false) // started by hand: the adapter leaving must not stop it
        starting = true
        startForegroundService(Intent(this, RecorderService::class.java).putExtra(RecorderService.EXTRA_SIMULATE, simulateOn)
            .putExtra(RecorderService.EXTRA_VEHICLE, selectedKey()))
    }

    // The car check connects by itself, so it cannot run while the recorder holds the adapter (one connection at
    // a time). The report is shown on screen; the one-line JSON result is appended to files/checks/carchecks.jsonl
    // (kept per vehicle choice inside the line, not in the recorder's databases).
    private fun checkCar() {
        val missing = needed().filter { checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED }
        if (missing.isNotEmpty()) { requestPermissions(missing.toTypedArray(), 2); return }
        if (AppState.engine != null) { AppState.add("the recorder is running: press Stop first (the adapter takes one connection)"); return }
        if (checking) return
        checking = true
        val key = selectedKey()
        val car = if (key == RecorderService.AUTO) "auto" else try { JSONObject(mobile.Mobile.vehicleByID(filesDir.path, key)).getString("dialect") } catch (e: Exception) { "" }
        if (car.isEmpty()) { checking = false; AppState.add("check car: the chosen vehicle is not in the garage"); return }
        val sim = simulateOn
        report.visibility = android.view.View.VISIBLE
        report.text = "Checking: connecting to the adapter (ignition ON, engine off is fine)..."
        Thread {
            val text = try {
                mobile.Mobile.touch()
                val out = if (sim) mobile.Mobile.checkSimulated(car, "from the phone (simulated)")
                else BleTransport(this, AppState::add).let { bt -> try { mobile.Mobile.check(car, "from the phone", bt) } finally { bt.close() } } // the adapter takes one link: never leave it held
                val (rep, json) = out.split("\n---\n", limit = 2).let { it[0] to it.getOrElse(1) { "" } }
                if (json.isNotEmpty() && !sim) {
                    val dir = java.io.File(filesDir, "checks").apply { mkdirs() }
                    java.io.File(dir, "carchecks.jsonl").appendText("{\"vehicle\":\"$car\",\"result\":$json}\n")
                }
                (if (sim) "SIMULATED CAR (plumbing test only)\n\n" else "") + rep
            } catch (x: Exception) { "Check failed: $x" }
            runOnUiThread { report.text = text; checking = false }
        }.start()
    }

    override fun onRequestPermissionsResult(code: Int, perms: Array<out String>, results: IntArray) {
        if (results.isNotEmpty() && results.all { it == PackageManager.PERMISSION_GRANTED }) { if (code == 2) checkCar() else start() }
        else AppState.add("permissions not granted: Bluetooth scan/connect and notifications are all needed")
    }

    private fun batteryExemption() {
        val pm = getSystemService(PowerManager::class.java)
        if (pm.isIgnoringBatteryOptimizations(packageName)) { AppState.add("battery optimization already off"); return }
        startActivity(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:$packageName")))
    }

    private fun backgroundAllowed() = getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(packageName)

    // Background use is what keeps the recorder alive with the screen off, so it is expected to be allowed; when it is not, a red
    // banner says so. The person grants it in a system dialog, so this is re-read on every refresh, which also covers coming back.
    private fun showBackgroundWarning() {
        bgWarning.visibility = if (backgroundAllowed()) android.view.View.GONE else android.view.View.VISIBLE
    }

    // The theme's strongest text colour (white on the dark theme). A TextView's own default is the dimmer secondary colour, which was
    // too faint for the information lines.
    private fun textPrimary(): Int {
        val a = obtainStyledAttributes(intArrayOf(android.R.attr.textColorPrimary))
        try { return a.getColor(0, 0xFFFFFFFF.toInt()) } finally { a.recycle() }
    }

    // The odometer, big: a small label, the number at twice the size, then how it is known (read, typed or estimated, and when).
    private fun showOdo(label: String, value: String, detail: String) {
        val sb = android.text.SpannableStringBuilder(label).append("\n").append(value).append("\n").append(detail)
        val v0 = label.length + 1; val v1 = v0 + value.length
        sb.setSpan(android.text.style.StyleSpan(android.graphics.Typeface.BOLD), 0, label.length, 0)
        sb.setSpan(android.text.style.RelativeSizeSpan(0.9f), 0, label.length, 0)
        sb.setSpan(android.text.style.RelativeSizeSpan(2.2f), v0, v1, 0)
        sb.setSpan(android.text.style.StyleSpan(android.graphics.Typeface.BOLD), v0, v1, 0)
        odoLine.text = sb
    }

    // Stop, and keep the recorder from starting again by itself. The adapter takes one Bluetooth connection, so this is also how
    // another program (the laptop, Car Scanner) gets it: nothing here holds it afterwards.
    private fun stopRecording() {
        starting = false
        AutoStart.holdOff(this) // you stopped it: the adapter flapping in and out of range must not start it again
        stopService(Intent(this, RecorderService::class.java))
        AppState.stopEngine() // also when the service is already gone and only an engine is left
    }

    // Ticking "Start when the OBD adapter is in range" lets go of everything this app holds on the adapter, just in case: a run in progress or
    // starting (its Bluetooth link: the adapter takes one connection and an adapter with a connection does not advertise, so Android's search
    // would not list it), and the hold-off a Stop left (so auto start is not ignoring the adapter). Unlike releaseAdapter() it sets no hold-off.
    private fun releaseHolds() {
        val held = AppState.engine != null || starting || AppState.gate.starting
        starting = false
        stopService(Intent(this, RecorderService::class.java))
        AppState.stopEngine() // idempotent; closes the database and the Bluetooth link
        AutoStart.release(this); AutoStart.setStartedByAdapter(this, false)
        val said = if (held) "recorder stopped, " else ""
        AppState.add("auto start ticked: ${said}no connection held, hold-off cleared")
        AutoLog.add(this, "auto start ticked: released any hold on the adapter (${said}hold-off cleared)")
    }

    private fun releaseAdapter() {
        stopRecording()
        AppState.add("adapter released: recorder stopped, no connection held, auto-start held off (press Start, or take the phone away for 60 s, to record again)")
    }

    // The menu at the top right: what is rarely used.
    private fun showMenu(anchor: android.view.View) {
        val running = AppState.engine != null
        val allowed = backgroundAllowed()
        val pm = PopupMenu(this, anchor)
        // The entries and their order are in MainMenu (three groups, each alphabetical); what changes with the state is set here.
        for ((i, e) in MainMenu.entries.withIndex()) {
            val item = pm.menu.add(e.group, e.id, i, e.title(allowed))
            when (e.id) {
                MainMenu.SIMULATE -> item.apply { isCheckable = true; isChecked = simulateOn; isEnabled = !running }
                MainMenu.CHECK_CAR -> item.isEnabled = !running && !checking
                MainMenu.BACKGROUND -> item.isEnabled = !allowed
            }
        }
        pm.menu.setGroupDividerEnabled(true)
        pm.setOnMenuItemClickListener {
            when (it.itemId) {
                MainMenu.SIMULATE -> { simulateOn = !simulateOn; true }
                MainMenu.CHECK_CAR -> { checkCar(); true }
                MainMenu.BACKGROUND -> { batteryExemption(); true }
                MainMenu.LIGHTS -> { startActivity(Intent(this, LightsActivity::class.java)); true }
                MainMenu.RELEASE -> { releaseAdapter(); true }
                MainMenu.VEHICLES -> { startActivity(Intent(this, GarageActivity::class.java)); true }
                MainMenu.DATABASES -> { startActivity(Intent(this, DatabasesActivity::class.java)); true }
                MainMenu.DIAGNOSTICS -> { startActivity(Intent(this, DiagnosticsActivity::class.java)); true }
                MainMenu.AUTO_LOG -> { startActivity(Intent(this, AutoLogActivity::class.java)); true }
                else -> false
            }
        }
        pm.show()
    }

    // The newest odometer known for the car, and how far to trust it: read from the car (and when), typed by the person (and when), or
    // an estimate (the reading plus the distance driven since, from the speed readings). Worked out in the Go core from the car's
    // database (mobile.OdometerInfo), at most every 10 s and off the screen thread; it shows the last car recorded when nothing runs.
    private fun showOdometerLine() {
        val settings = AppSettings.of(this)
        if (AppState.engine != null && AppState.folder.isNotEmpty()) settings.setLastFolder(AppState.folder)
        val folder = if (AppState.engine != null && AppState.folder.isNotEmpty()) AppState.folder else settings.lastFolder
        if (folder.isEmpty()) { showOdo("ODOMETER", "—", "no car recorded yet"); return }
        val now = System.currentTimeMillis()
        if (!odoFetching && (folder != odoFolder || now - odoFetchedAt > 10_000)) {
            odoFetching = true
            val dir = java.io.File(filesDir, folder).path
            Thread {
                val j = try { JSONObject(mobile.Mobile.odometerInfo(dir)) } catch (x: Exception) { null }
                runOnUiThread { odoJson = j; odoFolder = folder; odoFetchedAt = System.currentTimeMillis(); odoFetching = false }
            }.start()
        }
        val j = odoJson
        if (j == null || odoFolder != folder) { showOdo("ODOMETER", "…", "reading"); return }
        fun mi(v: Double) = "%,d".format(Math.round(v))
        fun at(ms: Long): String {
            val mins = ((now - ms) / 60000).coerceAtLeast(0)
            val ago = if (mins < 1) "just now" else if (mins < 120) "$mins min ago" else if (mins < 2880) "${mins / 60} h ago" else "${mins / 1440} days ago"
            return "$ago, ${Clock.dayHm(ms)}"
        }
        val kind = j.optString("kind", "none")
        if (kind == "none") { showOdo("ODOMETER", "none yet", "not read from this car and not typed in"); return }
        val base = j.getDouble("base_mi"); val baseMs = j.getLong("base_ms")
        val who = if (kind == "read") "read from the car" else "typed by you"
        if (j.optBoolean("approx")) {
            showOdo("ODOMETER · ESTIMATED", "≈ ${mi(j.getDouble("estimate_mi"))} mi",
                "${mi(base)} mi $who at ${at(baseMs)}, plus ${"%.1f".format(j.getDouble("driven_mi"))} mi driven since, worked out from the recorded speed.")
        } else showOdo(if (kind == "read") "ODOMETER · READ FROM THE CAR" else "ODOMETER · TYPED BY YOU", "${mi(base)} mi", at(baseMs))
    }

    // "Type odometer" appears only when it is needed: while recording a car whose plan does not read the odometer (a gas car has no
    // known source), or a car that should give it but has not after 90 s (the Prius reads it at 30 s). Gone once typed this run.
    private fun showOdometer(e: mobile.Engine?) {
        if (e == null) { odoTyped = false; odoButton.visibility = android.view.View.GONE; return }
        val show = try {
            val j = JSONObject(e.statusJSON())
            val planned = j.optBoolean("odometer_planned", true)
            val since = j.optLong("session_start_ms", 0)
            val secs = if (since > 0) (System.currentTimeMillis() - since) / 1000 else -1
            odoButton.text = if (planned) "Type odometer (the car has not given it yet)" else "Type odometer (this car's cannot be read)"
            j.getString("state") == "recording" && !j.getJSONObject("latest").has("odometer") && !odoTyped && (!planned || secs >= 90)
        } catch (x: Exception) { false }
        odoButton.visibility = if (show) android.view.View.VISIBLE else android.view.View.GONE
    }

    // The simulate box is for one run only: when the recorder stops, for any reason, it is cleared, so the
    // next Start is the real car unless the person ticks it again.
    // The state bar and the Start/Stop button. The recorder's own state (searching, listening, recording, paused) is
    // read from its status; "recording" means a session is open, that is, readings are being stored right now.
    // Each stage (the headline) stays on screen at least STAGE_HOLD_MS before another replaces it, so a fast start-up can be read: the bar and
    // the explanation under it change together, and the stage that was waiting is shown as soon as the hold ends. Within one stage the
    // timer and clock still update every second. Recording and "not recording" are never held: they answer a button or a real change.
    private var shownStage = ""
    private var shownStageAt = 0L
    private var held = false
    private var waitPending: String? = null

    // The active car, big, under the title: its name, in a colour that is the same for that car every time (so the Miata and the Prius are told
    // apart at a glance), and how the app knows it: read from the VIN, chosen from the list, or only selected (nothing recording yet).
    // Colours are never the state bar's green, amber, orange or red; red is for the simulated car and for "no car chosen".
    // " · partly verified" (how far this OBD_dialect has been checked on a real vehicle); the full text is in Diagnostics.
    private fun verifiedWord(dialectId: String, year: Int): String {
        if (dialectId.isEmpty()) return ""
        val t = mobile.Mobile.dialectVerified(dialectId, year.toLong())
        return if (t.isEmpty()) "" else "  ·  " + t.substringBefore(':')
    }

    private fun showCar(e: mobile.Engine?) {
        val palette = longArrayOf(0xFF6A1B9A, 0xFF4E342E, 0xFF0277BD, 0xFFAD1457, 0xFF37474F, 0xFF00838F)
        fun colour(id: String) = palette[Math.floorMod(id.hashCode(), palette.size)].toInt()
        fun nameOf(id: String) = vehicleTitles[id] ?: id
        val sel = selectedKey()
        val (title, sub, bg) = when {
            e != null && AppState.simulated -> Triple("SIMULATED CAR", "not a real car", 0xFFC62828.toInt())
            e != null -> Triple((AppState.carName.ifEmpty { nameOf(AppState.vehicle) }).uppercase(),
                (if (AppState.manual) "CHOSEN BY HAND: you stop it yourself (the VIN was not read)"
                else if (AppState.vin.isNotEmpty()) "identified by its VIN …${AppState.vin.takeLast(6)}" + (if (AppState.vehicle == "generic-obd2") ": no profile for this car, standard channels only" else "")
                else "chosen from the list") + verifiedWord(AppState.vehicle, AppState.year), colour(AppState.vehicleId.ifEmpty { AppState.vehicle }))
            AppState.needCar.isNotEmpty() -> Triple("NO VEHICLE CHOSEN", "the VIN could not be read: choose the vehicle in the list", 0xFFC62828.toInt())
            sel == RecorderService.AUTO -> Triple("CAR: AUTO", "the VIN is read when recording starts", 0xFF455A64.toInt())
            else -> Triple(nameOf(sel).uppercase(), "chosen by hand (you press Start and Stop)" + verifiedWord(vehicleDialects[sel].orEmpty(), vehicleYears[sel] ?: 0), colour(sel))
        }
        val hint = if (e == null && !starting) "  ·  tap to change the vehicle" else "  ·  wrong vehicle? tap to stop and choose" // the bar is the vehicle chooser; during a run it offers Stop and choose
        val sb = android.text.SpannableStringBuilder(title).append("\n").append(sub + hint)
        sb.setSpan(android.text.style.RelativeSizeSpan(0.65f), title.length + 1, sb.length, android.text.Spannable.SPAN_EXCLUSIVE_EXCLUSIVE)
        sb.setSpan(android.text.style.StyleSpan(android.graphics.Typeface.NORMAL), title.length + 1, sb.length, android.text.Spannable.SPAN_EXCLUSIVE_EXCLUSIVE)
        carBar.text = sb; carBar.setBackgroundColor(bg)
    }

    private fun showState(e: mobile.Engine?) {
        held = false; waitPending = null
        showStateNow(e)
        if (held) return // the old stage, with its own explanation, stays
        val w = waitPending
        // One short line is in the bar; the longer explanation opens when the bar (or this line) is tapped.
        if (w == null) waitLine.visibility = android.view.View.GONE
        else { waitLine.text = if (details) w else "Tap for the explanation."; waitLine.visibility = android.view.View.VISIBLE }
    }

    private fun showStateNow(e: mobile.Engine?) {
        // The big bar: a headline and, under it, the timer and the clock time of the next look or listen. The colour says what kind
        // of waiting it is: grey off, amber starting or trying right now, orange the adapter was not found (a wait before the next
        // try), blue connected and listening for the car, indigo connected but the car has been quiet a while (listening less
        // often), green recording, red a failed start.
        fun bar(headline: String, sub: String, bg: Long, fg: Long) {
            val t = System.currentTimeMillis()
            val immediate = headline.startsWith("●") || headline.startsWith("NOT RECORDING")
            if (headline != shownStage) {
                if (shownStage.isNotEmpty() && !immediate && t - shownStageAt < STAGE_HOLD_MS) { held = true; return }
                shownStage = headline; shownStageAt = t
                stateBar.announceForAccessibility(headline) // TalkBack says each new stage once (the countdown under it is not announced every second)
            }
            val sb = android.text.SpannableStringBuilder(headline)
            if (sub.isNotEmpty()) {
                sb.append("\n").append(sub)
                sb.setSpan(android.text.style.RelativeSizeSpan(0.62f), headline.length + 1, sb.length, android.text.Spannable.SPAN_EXCLUSIVE_EXCLUSIVE)
                sb.setSpan(android.text.style.StyleSpan(android.graphics.Typeface.NORMAL), headline.length + 1, sb.length, android.text.Spannable.SPAN_EXCLUSIVE_EXCLUSIVE)
            }
            stateBar.text = sb; stateBar.setBackgroundColor(bg.toInt()); stateBar.setTextColor(fg.toInt())
        }
        val on = e != null || starting
        toggle.text = if (on) "■  Stop recording" else "▶  Start recording"
        toggle.setBackgroundColor((if (on) 0xFFC62828 else 0xFF2E7D32).toInt())
        toggle.setTextColor(0xFFFFFFFF.toInt())
        lookNow.isEnabled = false // only while searching: anywhere else it would do nothing (or, in the recorder, drop a live link)
        if (e == null) {
            if (starting) bar("STARTING…", "", 0xFFF9A825, 0xFF000000)
            else if (AppState.needCar.isNotEmpty()) bar("NOT RECORDING", "choose the vehicle in the list, then Start", 0xFF8E0000, 0xFFFFFFFF)
            else if (AppState.error != null) bar("NOT RECORDING", "could not start", 0xFF8E0000, 0xFFFFFFFF)
            else bar("NOT RECORDING", "", 0xFF616161, 0xFFFFFFFF)
            return
        }
        val now = System.currentTimeMillis()
        fun clock(ms: Long) = Clock.hms(ms)
        fun dur(secs: Long): String { val s = secs.coerceAtLeast(0); return if (s >= 3600) "%d:%02d:%02d".format(s / 3600, s % 3600 / 60, s % 60) else "%d:%02d".format(s / 60, s % 60) }
        try {
            val j = JSONObject(e.statusJSON())
            when (j.getString("state")) {
                "recording" -> {
                    val since = j.optLong("session_start_ms", 0)
                    bar("●  RECORDING", "for ${dur(if (since > 0) (now - since) / 1000 else 0)}", 0xFF2E7D32, 0xFFFFFFFF)
                }
                "paused" -> bar("PAUSED", "another tool has the adapter", 0xFFF9A825, 0xFF000000)
                "listening" -> {
                    val q = j.optJSONObject("quiet") ?: JSONObject() // the back-off settings come from the recorder, not from this screen
                    val silent = j.optLong("silent_s", 0)
                    val gap = j.optLong("listen_gap_s", 0)
                    val next = j.optLong("next_listen_ms", 0)
                    if (gap > 0 && next > 0) {
                        bar("CONNECTED: CAR QUIET", "next listen in ${dur((next - now + 999) / 1000)}  ·  at ${clock(next)}  ·  every ${waitText(gap)}", 0xFF283593, 0xFFFFFFFF)
                        showWait("The bus has been silent for ${dur(silent)}, so to save power the phone listens only every ${waitText(gap)} (after ${waitText(q.optLong("after_s"))} of silence every ${waitText(q.optLong("gap_s"))}, after ${waitText(q.optLong("long_after_s"))} every ${waitText(q.optLong("long_gap_s"))}). A drive's first seconds can be missed by up to that gap. Any traffic puts it back to listening all the time; recording starts when the engine answers.")
                    } else {
                        bar("CONNECTED: LISTENING FOR THE CAR", "listening all the time  ·  bus silent for ${dur(silent)}", 0xFF1565C0, 0xFFFFFFFF)
                        showWait("Connected to the adapter and listening back to back. If the bus stays silent for ${waitText(q.optLong("after_s"))} it listens every ${waitText(q.optLong("gap_s"))}, then every ${waitText(q.optLong("long_gap_s"))} after ${waitText(q.optLong("long_after_s"))}, to save power. Once the car's bus is busy it checks the engine at most every 5 s, and recording starts when the engine answers.")
                    }
                }
                else -> {
                    lookNow.isEnabled = true
                    val next = j.optLong("next_look_ms", 0)
                    val tries = j.optInt("look_try", 0)
                    val why = j.optString("look_why", "")
                    if (next <= 0) bar("LOOKING FOR THE ADAPTER…", if (tries == 0) "trying now" else "trying again now  ·  try ${tries + 1}", 0xFFF9A825, 0xFF000000)
                    else bar("ADAPTER NOT FOUND", "next look in ${dur((next - now + 999) / 1000)}  ·  at ${clock(next)}  ·  try ${tries + 1}", 0xFFBF360C, 0xFFFFFFFF)
                    val text = StringBuilder()
                    if (tries > 0) text.append("Try $tries failed${if (why.isNotEmpty()) ": $why" else ""}. The wait after it is ${waitText(j.optLong("look_wait_s"))}; if the next try fails too it will be ${waitText(j.optLong("look_next_wait_s"))} (up to ${waitText(j.optLong("look_max_wait_s"))}).\n")
                    text.append("Press \"Look now\" to try at once and reset the back-off timer. It also looks at once when the adapter appears, the phone connects to a car's Bluetooth, starts charging, loses a Wi-Fi network, or you open this app.")
                    if (LookSoon.lastAt > 0) text.append("\nLast prompt to look: ${LookSoon.lastWhy}, at ${clock(LookSoon.lastAt)}.")
                    showWait(text.toString())
                }
            }
        } catch (x: Exception) { bar("ON", "status unreadable", 0xFFF9A825, 0xFF000000) }
    }

    private fun showWait(text: String) { waitPending = text }

    // 30 -> "30 s", 60 -> "1 min", 3600 -> "1 h".
    private fun waitText(s: Long) = when { s > 0 && s % 3600 == 0L -> "${s / 3600} h"; s > 0 && s % 60 == 0L -> "${s / 60} min"; else -> "$s s" }

    private fun render() {
        showBackgroundWarning()
        val e = AppState.engine
        // The red banner: while the simulated car runs, and also while the menu's "Simulate car" is on and nothing runs yet, so the next
        // Start is never a surprise.
        if (e != null && AppState.simulated) {
            banner.text = "SIMULATED CAR: not the real car, data goes to the separate simulated database"; banner.visibility = android.view.View.VISIBLE
        } else if (e == null && simulateOn) {
            banner.text = "SIMULATE CAR IS ON: the next Start uses the simulated car, not the real one (menu ☰ to turn it off)"; banner.visibility = android.view.View.VISIBLE
        } else if (e == null && AppState.needCar.isNotEmpty()) {
            banner.text = "COULD NOT READ THE CAR'S VIN (${AppState.needCar}). Nothing is recording. Choose the vehicle in the Vehicle list (add it by hand if it is not there), then press Start."; banner.visibility = android.view.View.VISIBLE
        } else banner.visibility = android.view.View.GONE
        if (wasRunning && e == null) simulateOn = false
        wasRunning = e != null
        if (e != null || AppState.error != null || AppState.needCar.isNotEmpty()) starting = false
        showState(e)
        showCar(e)
        showAuto()
        showOdometer(e)
        manualLine.visibility = if ((e != null && AppState.manual) || (e == null && selectedKey() in manualIds)) android.view.View.VISIBLE else android.view.View.GONE
        showOdometerLine()
        carBar.isEnabled = true // during a run a tap offers "Stop and choose" (wrongVehicle)
    }
}

// How long a stage of the big bar stays on screen before the next one may replace it (see showState).
private const val STAGE_HOLD_MS = 3000L
private const val ADD_VEHICLE = "add" // the last entry of the Vehicle list: opens the dialog that adds a vehicle by hand
