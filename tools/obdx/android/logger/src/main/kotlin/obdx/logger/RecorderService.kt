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
    @Volatile var vehicle = "" // the profile id the engine runs for (the car whose database it writes)
    @Volatile var autoStarted = false // the recorder was started by the adapter coming into range (AutoStart), so going out of range stops it
    @Volatile var adapterInRange = false // the system last told us the watched adapter appeared (true) or went away (false)
    @Volatile var vin = "" // the VIN the "Auto" choice read from the car for this run ("" when not identified by VIN)
    @Volatile var folder = "" // the database folder (inside the app files) the engine writes: the garage marks that car
    @Volatile var unconfirmed = "" // Auto could not read the VIN: why (the run uses the last car used, in its own folder)
    @Volatile var simulated = false // true while the engine runs against the simulated car
    private val lines = ConcurrentLinkedDeque<String>()

    fun add(s: String) {
        Log.i("obdx", s)
        lines.addLast(java.text.SimpleDateFormat("HH:mm:ss", java.util.Locale.US).format(java.util.Date()) + "  " + s)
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
        if (AppState.engine == null) {
            val sim = intent?.getBooleanExtra(EXTRA_SIMULATE, false) ?: false
            val vehicle = intent?.getStringExtra(EXTRA_VEHICLE) ?: ""
            thread(name = "obdx-start") {
                try {
                    mobile.Mobile.touch()
                    // One database folder per car, and one for the simulated car: readings of different cars, or
                    // simulated ones, must never mix. The simulated car is a Prius, whatever vehicle is chosen.
                    val bt = BleTransport(this, AppState::add)
                    var car = vehicle // the profile id to run
                    var vin = ""
                    var folder = if (sim) "db-sim" else mobile.Mobile.dbFolder(vehicle)
                    if (!sim && vehicle == AUTO) {
                        // "Auto": read the VIN from the car and use that car's profile and its own database folder. If
                        // the car does not answer, record on the default profile in a folder of its own, so nothing mixes.
                        try {
                            val c = JSONObject(mobile.Mobile.identify(filesDir.path, bt))
                            car = c.getString("profile"); folder = c.getString("folder"); vin = c.getString("vin")
                            AppState.add("VIN ${c.getString("vin")}: ${c.getString("name")}, folder $folder")
                        } catch (e: Exception) {
                            // Never the Prius by default (it was recorded on a Miata): the last car used, or nothing. Never into a known car's
                            // database either: it may be another car.
                            val last = getSharedPreferences("MainActivity", MODE_PRIVATE).getString("last_car", "") ?: ""
                            if (last.isEmpty()) throw IllegalStateException("could not identify the car (${e.message}) and no car has been used before: choose the car from the list and press Start")
                            car = last; folder = "db-unidentified"; AppState.unconfirmed = e.message ?: "no VIN"
                            AppState.add("could not identify the car (${e.message}): recording as the last car used ($last), NOT CONFIRMED, in its own folder, $folder")
                        }
                    }
                    // One database folder per car, and one for the simulated car: readings of different cars, or
                    // simulated ones, must never mix. The simulated car is a Prius, whatever vehicle is chosen.
                    val dir = File(filesDir, folder).apply { mkdirs() }
                    val log = mobile.Logger { AppState.add(it) }
                    AppState.engine = if (sim) mobile.Mobile.startSimulated(dir.path, "", "", 0, 0, 0, log)
                    else mobile.Mobile.start(dir.path, "", car, bt, log)
                    AppState.folder = folder
                    if (!sim && car.isNotEmpty() && AppState.unconfirmed.isEmpty()) getSharedPreferences("MainActivity", MODE_PRIVATE).edit().putString("last_car", car).apply()
                    // A marker that says which car this recording belongs to (the garage knows it by folder too).
                    if (vin.isNotEmpty()) AppState.engine?.mark("vin: $vin")
                    AppState.vin = vin
                    AppState.vehicle = if (sim) "" else car.ifEmpty { mobile.Mobile.vehicles().lines().first().substringBefore('\t') }
                    AppState.simulated = sim
                    AppState.error = null
                    AppState.add((if (sim) "SIMULATED car: " else "") + "recorder started, database ${dir.path}")
                } catch (e: Exception) {
                    AppState.error = e.toString()
                    AppState.add("could not start: $e")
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
        val e = AppState.engine
        AppState.engine = null
        AppState.vin = ""
        AppState.unconfirmed = ""
        // The "Simulate car" box is for one run only (MainActivity keeps it in its own preferences file).
        getSharedPreferences("MainActivity", MODE_PRIVATE).edit().putBoolean("simulate", false).apply()
        if (e != null) thread(name = "obdx-stop") {
            try { e.stop(); AppState.add("recorder stopped") } catch (x: Exception) { AppState.add("stop: $x") }
        }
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
        const val AUTO = "auto" // as a vehicle: identify the car from its VIN
    }
}
