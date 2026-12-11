// RecorderService.kt: the foreground service that keeps the Go recorder (mobile.Engine) alive while the
// screen is off. It owns the engine, shows one notification (state, coolant), and is the only place the
// database folder is chosen (filesDir/db). AppState is the small shared view the screen reads.
package obdx.logger

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.util.Log
import org.json.JSONObject
import java.io.File
import java.util.concurrent.ConcurrentLinkedDeque
import kotlin.concurrent.thread

object AppState {
    @Volatile var engine: mobile.Engine? = null
    @Volatile var error: String? = null
    @Volatile var vehicle = "" // the OBD_dialect id the engine runs for
    @Volatile var autoStarted = false // the recorder was started by the adapter coming into range (AutoStart), so going out of range stops it
    @Volatile var adapterInRange = false // the system last told us the watched adapter appeared (true) or went away (false)
    @Volatile var carName = "" // the garage's name for the car Auto identified (the nickname when there is one), "" when not identified
    @Volatile var manual = false // the vehicle was chosen from the list (no VIN read from the car): the person starts and stops it, nothing else does
    @Volatile var vehicleId = "" // the garage id of the vehicle recorded: its VIN, or manual-N
    @Volatile var vin = "" // the VIN the "Auto" choice read from the car for this run ("" when not identified by VIN)
    @Volatile var folder = "" // the database folder (inside the app files) the engine writes: the garage marks that car
    @Volatile var needCar = "" // Auto could not read the VIN: why. Nothing is recorded; the screen asks the person to choose the car
    @Volatile var simulated = false // true while the engine runs against the simulated car
    private val lines = ConcurrentLinkedDeque<String>()
    private val lock = Any()
    @Volatile var startGen = 0 // bumped by every stop: a start that finishes under an older number is stale and must not publish its engine
    @Volatile var startingGen = -1 // the startGen of the start thread that is working (reading the VIN, connecting), or -1: a second start must not begin beside it, but one after a stop may

    /** Stops whatever engine there is, whether or not the service still exists (a stale start can leave an engine behind). Idempotent. */
    fun stopEngine() {
        val e = synchronized(lock) { startGen++; val x = engine; engine = null; x }
        vin = ""; carName = ""; manual = false; vehicleId = ""
        if (e != null) thread(name = "obdx-stop") {
            try { e.stop(); add("recorder stopped") } catch (x: Exception) { add("stop: $x") }
        }
    }

    /** Publishes a started engine unless a stop came while it was starting: then the engine is stopped at once and false is returned. */
    fun publish(gen: Int, e: mobile.Engine): Boolean {
        synchronized(lock) {
            if (gen == startGen) { engine = e; return true }
        }
        thread(name = "obdx-stop-stale") { try { e.stop() } catch (x: Exception) { } }
        return false
    }

    fun add(s: String) {
        Log.i("obdx", s)
        lines.addLast(Clock.hms() + "  " + s)
        while (lines.size > 300) lines.pollFirst()
    }

    fun log(): List<String> = lines.toList()
}

class RecorderService : Service() {
    private val ui = Handler(Looper.getMainLooper())
    private val refresh = object : Runnable {
        override fun run() {
            notify(summary())
            ui.postDelayed(this, 5000)
        }
    }

    private val triggers by lazy { LookTriggers(this) } // what makes a searching recorder look at once (LookSoon)

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel(CHANNEL, "Recorder", NotificationManager.IMPORTANCE_LOW))
        startForeground(NOTE_ID, build("starting"), ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE)
        if (AppState.engine == null && AppState.startingGen != AppState.startGen) {
            val gen = AppState.startGen
            AppState.startingGen = gen
            val sim = intent?.getBooleanExtra(EXTRA_SIMULATE, false) ?: false
            // No choice saved yet (a start before the screen was ever opened) means Auto, never the default car: nothing is guessed.
            val vehicle = intent?.getStringExtra(EXTRA_VEHICLE).orEmpty().ifEmpty { AUTO }
            thread(name = "obdx-start") {
                try {
                    mobile.Mobile.touch()
                    // One database folder per car, and one for the simulated car: readings of different cars, or
                    // simulated ones, must never mix. The simulated car is a Prius, whatever vehicle is chosen.
                    val bt = BleTransport(this, AppState::add)
                    var car = vehicle // the profile id to run
                    var vin = ""
                    var carName = ""
                    // Data kept in a pre-VIN folder (db, db-mazda-nc...) is copied onto its vehicle's own folder first; the old folder stays until confirmed.
                    if (!sim) try { mobile.Mobile.rematch(filesDir.path).lines().filter { it.isNotBlank() }.forEach { AppState.add(it) } } catch (e: Exception) { AppState.add("re-match: $e") }
                    if (!sim) try { mobile.Mobile.migrateFolders(filesDir.path).lines().filter { it.isNotBlank() }.forEach { AppState.add(it) } } catch (e: Exception) { AppState.add("folder migration: $e") }
                    var folder = "db-sim"
                    var vehicleId = ""
                    var manual = false
                    if (!sim && vehicle != AUTO) {
                        // A vehicle chosen from the list (added by hand, or any vehicle in the garage): its dialect, name and folder come
                        // from the garage and the VIN is not read from the car, so nothing starts or stops it but the person.
                        try {
                            val v = JSONObject(mobile.Mobile.vehicleByID(filesDir.path, vehicle))
                            car = v.getString("dialect"); folder = v.getString("folder"); vehicleId = v.getString("id"); manual = true
                            carName = v.optString("nickname").ifEmpty { v.getString("name") }
                            vin = v.optString("vin")
                            AppState.add("vehicle chosen by hand: $carName (${if (vin.isEmpty()) "no VIN" else "VIN $vin from the garage, not read from the car"}), OBD_dialect $car, folder $folder")
                            AutoLog.add(this, "started by hand: $carName, folder $folder")
                        } catch (e: Exception) {
                            AppState.error = "unknown vehicle $vehicle: ${e.message}"
                            AppState.add("could not start: ${AppState.error}")
                            stopSelf()
                            return@thread
                        }
                    }
                    if (!sim && vehicle == AUTO) {
                        // "Auto": read the VIN from the car and use that car's profile and its own database folder. If
                        // the car does not answer, nothing is recorded and the person is asked to choose the car.
                        // The car may still be waking when the adapter appears (the ECU may not answer the VIN request in the
                        // first seconds; the Elantra took 34 s), so the read is tried again, about 2.7 minutes in all, before giving up.
                        var c: JSONObject? = null
                        var why = ""
                        for ((n, wait) in VIN_WAITS.withIndex()) {
                            if (wait > 0) {
                                AppState.add("VIN not read yet ($why); trying again in $wait s")
                                Thread.sleep(wait * 1000L)
                            }
                            if (AppState.startGen != gen) { AutoLog.add(this, "VIN read abandoned: Stop pressed"); AppState.add("stopped while reading the VIN"); return@thread }
                            try {
                                c = JSONObject(mobile.Mobile.identify(filesDir.path, bt))
                                AutoLog.add(this, "VIN read on try ${n + 1}: ${c.getString("vin")}")
                                break
                            } catch (e: Exception) {
                                why = e.message ?: "no answer"
                                AutoLog.add(this, "VIN read try ${n + 1} failed: $why")
                            }
                        }
                        if (c == null) {
                            // Never guess: a Prius profile on a Miata (or the reverse) records the wrong channels under the wrong car.
                            // Stop, say so, and let the person choose the car (the list is locked while recording). No hold-off: the
                            // adapter appearing again (the car started again) must get a new try; each try is bounded.
                            AppState.needCar = why
                            AppState.add("could not identify the car ($why): not recording; choose the car from the list")
                            AutoLog.add(this, "gave up: no VIN after ${VIN_WAITS.size} tries; nothing recorded, the next time the adapter appears it tries again")
                            bt.close()
                            stopSelf()
                            return@thread
                        }
                        car = c.getString("dialect"); folder = c.getString("folder"); vin = c.getString("vin"); vehicleId = c.optString("id", vin)
                        carName = c.optString("nickname").ifEmpty { c.getString("name") }
                        AppState.add("VIN ${c.getString("vin")}: ${c.getString("name")}, folder $folder")
                    }
                    // One database folder per car, and one for the simulated car: readings of different cars, or
                    // simulated ones, must never mix. The simulated car is a Prius, whatever vehicle is chosen.
                    val dir = File(filesDir, folder).apply { mkdirs() }
                    val log = mobile.Logger { AppState.add(it) }
                    val started = if (sim) mobile.Mobile.startSimulated(dir.path, "", "", 0, 0, 0, log)
                    else mobile.Mobile.start(dir.path, "", car, bt, log)
                    if (!AppState.publish(gen, started)) { AppState.add("stopped while starting: that engine was stopped, nothing records"); return@thread }
                    AppState.folder = folder
                    // Remembered for the odometer estimate (OdometerProvider), which must work when the recorder is off or this
                    // process was restarted: which car's database, and which profile, the last real run used.
                    if (!sim) getSharedPreferences("lastcar", MODE_PRIVATE).edit().putString("folder", folder).putString("vehicle", car.ifEmpty { mobile.Mobile.dialects().lines().first().substringBefore('\t') }).apply()
                    // A marker that says which car this recording belongs to (the garage knows it by folder too).
                    // "vin:" only when the VIN was read from the car; a vehicle chosen from the list says so instead.
                    if (manual) AppState.engine?.mark("vehicle chosen by hand: $carName" + (if (vin.isNotEmpty()) " (VIN $vin from the garage, not read)" else " (no VIN)"))
                    else if (vin.isNotEmpty()) AppState.engine?.mark("vin: $vin")
                    AppState.vin = vin
                    AppState.manual = manual
                    AppState.vehicleId = vehicleId
                    AppState.carName = carName
                    AppState.vehicle = if (sim) "" else car.ifEmpty { mobile.Mobile.dialects().lines().first().substringBefore('\t') }
                    AppState.simulated = sim
                    AppState.error = null
                    AppState.add((if (sim) "SIMULATED car: " else "") + "recorder started, database ${dir.path}")
                } catch (e: Exception) {
                    AppState.error = e.toString()
                    AppState.add("could not start: $e")
                    stopSelf() // do not leave an idle foreground service behind
                } finally {
                    if (AppState.startingGen == gen) AppState.startingGen = -1
                }
            }
        }
        triggers.register()
        ui.removeCallbacks(refresh)
        ui.postDelayed(refresh, 2000)
        return START_STICKY
    }

    override fun onDestroy() {
        ui.removeCallbacks(refresh)
        triggers.unregister()
        // The "Simulate car" box is for one run only (MainActivity keeps it in its own preferences file).
        getSharedPreferences("MainActivity", MODE_PRIVATE).edit().putBoolean("simulate", false).apply()
        AppState.stopEngine()
        super.onDestroy()
    }

    private fun summary(): String {
        val e = AppState.engine ?: return AppState.error ?: "starting"
        return try {
            val j = JSONObject(e.statusJSON())
            val coolant = j.getJSONObject("latest").optJSONObject("coolant")
            val raw = j.getString("state")
            val state = (if (AppState.simulated) "SIMULATED " else "") + (if (raw == "recording") "● RECORDING" else "on, $raw (not recording)")
            if (coolant == null) state else {
                val c = coolant.getDouble("value") // decoded coolant is in Celsius; show F first
                "$state, coolant %.0f°F (%.0f°C)".format(c * 9 / 5 + 32, c)
            }
        } catch (x: Exception) {
            "status unreadable: $x"
        }
    }

    private fun notify(text: String) =
        getSystemService(NotificationManager::class.java).notify(NOTE_ID, build(text))

    private fun build(text: String): Notification {
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        return Notification.Builder(this, CHANNEL)
            .setSmallIcon(android.R.drawable.stat_sys_data_bluetooth)
            .setContentTitle("obdx recorder")
            .setContentText(text)
            .setContentIntent(open)
            .setOngoing(true)
            .build()
    }

    companion object {
        private const val CHANNEL = "recorder"
        private const val NOTE_ID = 1
        const val EXTRA_SIMULATE = "simulate"
        const val EXTRA_VEHICLE = "vehicle"
        // Seconds to wait before each VIN try: the first at once, five more 5 s apart, then the gaps grow (10, 20, 40, 60): 160 s in all.
        val VIN_WAITS = intArrayOf(0, 5, 5, 5, 5, 5, 10, 20, 40, 60)
        const val AUTO = "auto" // as a vehicle: identify it from its VIN (the only way anything starts by itself)
    }
}
