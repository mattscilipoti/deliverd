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
import android.widget.EditText
import android.widget.AdapterView
import android.widget.ArrayAdapter
import android.widget.LinearLayout
import android.widget.Spinner
import android.widget.ScrollView
import android.widget.TextView
import org.json.JSONObject

class MainActivity : Activity() {
    private lateinit var status: TextView
    private lateinit var log: TextView
    private lateinit var simulate: CheckBox
    private lateinit var banner: TextView
    private lateinit var stateBar: TextView
    private lateinit var toggle: Button
    private var starting = false // Start was pressed and the recorder is not up yet
    private lateinit var vehicle: Spinner
    private var vehicleIds = listOf<String>()
    private var vehicleNames = listOf<String>()
    private var wasRunning = false
    private lateinit var battery: Button
    private lateinit var checkButton: Button
    private lateinit var report: TextView
    @Volatile private var checking = false
    private val ui = Handler(Looper.getMainLooper())
    private val tick = object : Runnable {
        override fun run() {
            render()
            ui.postDelayed(this, 1000)
        }
    }

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(24, 24, 24, 24) }
        // Android 15+ draws apps edge to edge (under the status bar, the camera cutout and the gesture bar):
        // keep the content clear of them, or the top row hides behind the bar.
        col.setOnApplyWindowInsetsListener { v, insets ->
            val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
            v.setPadding(24 + bars.left, 24 + bars.top, 24 + bars.right, 24 + bars.bottom)
            WindowInsets.CONSUMED
        }
        col.addView(TextView(this).apply { text = "obdx logger"; textSize = 20f })
        // Which Go source this app's core was built from (see ../../../../../core-stamp.sh): if it is not what you expect,
        // the phone is behind the code: run check-installed.sh on the host.
        col.addView(TextView(this).apply { text = "core: " + mobile.Mobile.build(); textSize = 11f; typeface = android.graphics.Typeface.MONOSPACE; setPadding(0, 0, 0, 16) })
        // The big bar says, in one glance, whether anything is being recorded: grey off, amber on and waiting for the
        // car, green recording (with how long), red when the last start failed.
        stateBar = TextView(this).apply {
            textSize = 22f; typeface = android.graphics.Typeface.DEFAULT_BOLD; gravity = android.view.Gravity.CENTER
            setPadding(16, 28, 16, 28)
        }
        col.addView(stateBar, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { bottomMargin = 12 })
        // Red banner while the simulated car is running, so simulated data is never mistaken for the real car's.
        banner = TextView(this).apply {
            text = "SIMULATED CAR: not the real car, data goes to the separate simulated database"
            setBackgroundColor(0xFFC62828.toInt()); setTextColor(0xFFFFFFFF.toInt())
            textSize = 16f; setPadding(16, 12, 16, 12); visibility = android.view.View.GONE
        }
        col.addView(banner)
        fun button(label: String, f: () -> Unit) = Button(this).apply { text = label; setOnClickListener { f() } }
        val row = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
        // One button: Start when nothing runs, Stop when it does (or is starting).
        toggle = button("Start recording") {
            if (AppState.engine != null || starting) { starting = false; stopService(Intent(this, RecorderService::class.java)) } else start()
        }
        row.addView(toggle, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 2f))
        row.addView(button("Look now") { AppState.engine?.wake() })
        row.addView(button("Mark") { AppState.engine?.mark("mark from the phone") })
        col.addView(row)
        col.addView(button("Type odometer (from the dash)") { typeOdometer() })
        // One-shot read of a car you might buy: VIN, lamp, trouble codes, readiness monitors. Not a recording.
        checkButton = button("Check car (codes, VIN, readiness)") { checkCar() }
        col.addView(checkButton)
        // Which car the recorder is for: it picks the channels read and the database folder (one per car).
        val cars = mobile.Mobile.vehicles().lines().filter { it.contains('\t') }.map { it.split('\t', limit = 2) }
        vehicleIds = listOf(RecorderService.AUTO) + cars.map { it[0] }
        vehicleNames = listOf("Auto: identify the car by its VIN") + cars.map { it[1] }
        col.addView(TextView(this).apply { text = "Vehicle (database folder per car)"; setPadding(0, 16, 0, 0) })
        vehicle = Spinner(this).apply {
            adapter = ArrayAdapter(this@MainActivity, android.R.layout.simple_spinner_dropdown_item, vehicleNames)
            val saved = getPreferences(MODE_PRIVATE).getString("vehicle", vehicleIds.firstOrNull() ?: "")
            setSelection(vehicleIds.indexOf(saved).coerceAtLeast(0))
            onItemSelectedListener = object : AdapterView.OnItemSelectedListener {
                override fun onItemSelected(p: AdapterView<*>?, v: android.view.View?, i: Int, id: Long) {
                    getPreferences(MODE_PRIVATE).edit().putString("vehicle", vehicleIds[i]).apply()
                }
                override fun onNothingSelected(p: AdapterView<*>?) {}
            }
        }
        col.addView(vehicle)
        simulate = CheckBox(this).apply {
            text = "Simulate car (no Bluetooth; separate database)"
            isChecked = getPreferences(MODE_PRIVATE).getBoolean("simulate", false)
            setOnCheckedChangeListener { _, on -> getPreferences(MODE_PRIVATE).edit().putBoolean("simulate", on).apply() }
        }
        col.addView(simulate)
        battery = button("Allow background use (battery)") { batteryExemption() }
        col.addView(battery)
        col.addView(autoBox())
        col.addView(button("Cars (garage)") { startActivity(Intent(this, GarageActivity::class.java)) })
        status = TextView(this).apply { textSize = 16f; setPadding(0, 24, 0, 24) }
        col.addView(status)
        report = TextView(this).apply { textSize = 12f; typeface = android.graphics.Typeface.MONOSPACE; setTextIsSelectable(true); visibility = android.view.View.GONE }
        col.addView(report)
        log = TextView(this).apply { textSize = 11f; typeface = android.graphics.Typeface.MONOSPACE }
        col.addView(ScrollView(this).apply { addView(log) }, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        setContentView(col)
    }

    // Start by itself when the adapter comes into range (AutoStart). The box is on when an adapter is chosen.
    private fun autoBox() = CheckBox(this).apply {
        text = "Start when the OBD adapter is in range"
        isChecked = AutoStart.address(this@MainActivity) != null
        setOnCheckedChangeListener { b, on ->
            if (on && AutoStart.address(this@MainActivity) == null) {
                val missing = needed().filter { checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED }
                if (missing.isNotEmpty()) { requestPermissions(missing.toTypedArray(), 1); b.isChecked = false; return@setOnCheckedChangeListener }
                AutoStart.enable(this@MainActivity) { err ->
                    if (err != null) { AppState.add("auto start: $err"); b.isChecked = false } else AppState.add("auto start on: ${AutoStart.address(this@MainActivity)}")
                }
            } else if (!on) { AutoStart.disable(this@MainActivity); AppState.add("auto start off") }
        }
    }

    override fun onResume() { super.onResume(); ui.post(tick) }
    override fun onPause() { ui.removeCallbacks(tick); super.onPause() }

    // For a car whose odometer the recorder cannot read: the person types what the dash shows, and the recorder saves
    // it as a marker (the anchor that the distance driven since is added to). It is the person's reading, not a
    // recorded one.
    private fun typeOdometer() {
        val e = AppState.engine
        if (e == null) { AppState.add("start the recorder first: the odometer is saved with the car's database"); return }
        val input = EditText(this).apply { inputType = InputType.TYPE_CLASS_NUMBER; hint = "miles, as shown on the dash" }
        AlertDialog.Builder(this).setTitle("Odometer now")
            .setView(input)
            .setPositiveButton("Save") { _, _ ->
                val miles = input.text.toString().trim().toLongOrNull()
                if (miles == null) { AppState.add("odometer not saved: not a number"); return@setPositiveButton }
                try { e.setOdometer(miles); AppState.add("odometer typed: $miles mi (saved as a marker)") }
                catch (x: Exception) { AppState.add("odometer not saved: ${x.message}") }
            }
            .setNegativeButton("Cancel", null).show()
    }

    private fun needed() = arrayOf(Manifest.permission.BLUETOOTH_SCAN, Manifest.permission.BLUETOOTH_CONNECT, Manifest.permission.POST_NOTIFICATIONS)

    private fun start() {
        val missing = needed().filter { checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED }
        if (missing.isNotEmpty()) { requestPermissions(missing.toTypedArray(), 1); return }
        if (AppState.engine != null) { AppState.add("already running; press Stop first to change the mode"); return }
        AppState.error = null
        starting = true
        startForegroundService(Intent(this, RecorderService::class.java).putExtra(RecorderService.EXTRA_SIMULATE, simulate.isChecked)
            .putExtra(RecorderService.EXTRA_VEHICLE, vehicleIds.getOrElse(vehicle.selectedItemPosition) { "" }))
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
        val car = vehicleIds.getOrElse(vehicle.selectedItemPosition) { "" }
        val sim = simulate.isChecked
        checkButton.isEnabled = false
        report.visibility = android.view.View.VISIBLE
        report.text = "Checking: connecting to the adapter (ignition ON, engine off is fine)..."
        Thread {
            val text = try {
                mobile.Mobile.touch()
                val out = if (sim) mobile.Mobile.checkSimulated(car, "from the phone (simulated)")
                else mobile.Mobile.check(car, "from the phone", BleTransport(this, AppState::add))
                val (rep, json) = out.split("\n---\n", limit = 2).let { it[0] to it.getOrElse(1) { "" } }
                if (json.isNotEmpty() && !sim) {
                    val dir = java.io.File(filesDir, "checks").apply { mkdirs() }
                    java.io.File(dir, "carchecks.jsonl").appendText("{\"vehicle\":\"$car\",\"result\":$json}\n")
                }
                (if (sim) "SIMULATED CAR (plumbing test only)\n\n" else "") + rep
            } catch (x: Exception) { "Check failed: $x" }
            runOnUiThread { report.text = text; checkButton.isEnabled = true; checking = false }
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

    // Shows whether Android lets the recorder run in the background (battery optimization off). The person
    // grants it in a system dialog, so this is re-read on every refresh, which also covers coming back from it.
    private fun showBatteryState() {
        val allowed = getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(packageName)
        battery.text = if (allowed) "✓ Background use allowed" else "Allow background use (battery)"
        battery.isEnabled = !allowed
    }

    // The simulate box is for one run only: when the recorder stops, for any reason, it is cleared, so the
    // next Start is the real car unless the person ticks it again.
    // The state bar and the Start/Stop button. The recorder's own state (searching, watching, recording, paused) is
    // read from its status; "recording" means a session is open, that is, readings are being stored right now.
    private fun showState(e: mobile.Engine?) {
        fun bar(text: String, bg: Long, fg: Long) { stateBar.text = text; stateBar.setBackgroundColor(bg.toInt()); stateBar.setTextColor(fg.toInt()) }
        val on = e != null || starting
        toggle.text = if (on) "■  Stop recording" else "▶  Start recording"
        toggle.setBackgroundColor((if (on) 0xFFC62828 else 0xFF2E7D32).toInt())
        toggle.setTextColor(0xFFFFFFFF.toInt())
        if (e == null) {
            if (starting) bar("STARTING…", 0xFFF9A825, 0xFF000000)
            else if (AppState.error != null) bar("NOT RECORDING: could not start", 0xFF8E0000, 0xFFFFFFFF)
            else bar("NOT RECORDING", 0xFF616161, 0xFFFFFFFF)
            return
        }
        try {
            val j = JSONObject(e.statusJSON())
            when (j.getString("state")) {
                "recording" -> {
                    val since = j.optLong("session_start_ms", 0)
                    val secs = if (since > 0) ((System.currentTimeMillis() - since) / 1000).coerceAtLeast(0) else 0
                    bar("●  RECORDING  %d:%02d".format(secs / 60, secs % 60), 0xFF2E7D32, 0xFFFFFFFF)
                }
                "paused" -> bar("PAUSED: another tool has the adapter", 0xFFF9A825, 0xFF000000)
                "watching" -> bar("ON: waiting for the car (not recording yet)", 0xFFF9A825, 0xFF000000)
                else -> bar("ON: looking for the adapter (not recording yet)", 0xFFF9A825, 0xFF000000)
            }
        } catch (x: Exception) { bar("ON (status unreadable)", 0xFFF9A825, 0xFF000000) }
    }

    private fun render() {
        showBatteryState()
        val e = AppState.engine
        banner.visibility = if (e != null && AppState.simulated) android.view.View.VISIBLE else android.view.View.GONE
        if (wasRunning && e == null) simulate.isChecked = false  // the listener saves it
        wasRunning = e != null
        if (e != null || AppState.error != null) starting = false
        showState(e)
        checkButton.isEnabled = e == null && !checking  // one adapter connection: not while recording
        vehicle.isEnabled = e == null  // the car is fixed for a run: Stop first to change it
        status.text = if (e == null) (AppState.error ?: "not running") else try {
            val j = JSONObject(e.statusJSON())
            val car = vehicleNames.getOrNull(vehicleIds.indexOf(AppState.vehicle).takeIf { it >= 0 && !AppState.simulated } ?: -1)
            val sb = StringBuilder("${if (AppState.simulated) "SIMULATED CAR: " else if (car != null) "$car: " else ""}${j.getString("state")}  (${j.getInt("reads")} coolant reads, ${j.getInt("missed")} missed)\n")
            // Volts is the adapter's own reading while watching, and the ECU's while recording. The recorder only
            // reads the adapter's after it hears bus traffic (a silent bus costs nothing), so it can be unknown.
            val volts = j.getDouble("volts")
            val voltsLabel = if (j.getString("state") == "recording") "ECU volts" else "adapter volts"
            sb.append(if (volts > 0) "$voltsLabel: %.1f V\n".format(volts) else "$voltsLabel: -- (read only while the bus is busy)\n")
            val latest = j.getJSONObject("latest")
            for (k in latest.keys().asSequence().sorted()) {
                val r = latest.getJSONObject(k)
                sb.append("$k = ${if (r.optString("text").isNotEmpty()) r.getString("text") else "%.1f".format(r.getDouble("value"))}\n")
            }
            sb.toString()
        } catch (x: Exception) { "status unreadable: $x" }
        log.text = AppState.log().takeLast(120).joinToString("\n")
    }
}
