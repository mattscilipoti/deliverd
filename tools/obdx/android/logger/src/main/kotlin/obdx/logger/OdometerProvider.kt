// OdometerProvider.kt: read-only ContentProvider that hands the latest odometer reading to the triplog app on
// the same phone (content://obdx.logger.odometer/latest, columns miles and at_ms). The adapter takes one
// Bluetooth connection and this app owns it, so triplog asks here instead of connecting. No rows when the
// recorder is not running or has not read the odometer yet. call("read_now") asks the engine for one fresh read
// (it shows up in the next query about 5 s later; ok=false when the recorder is not running). call("status")
// says whether it is recording, for which car (profile id) and whether that is the simulated car. The path /estimate gives the guessed
// odometer for the last car (newest read or typed reading plus the distance driven since, from the speed readings), also when
// the recorder is off. call("set_odometer", miles) saves a typed reading as the anchor of that guess. Nothing else is exposed.
package obdx.logger

import android.content.ContentProvider
import android.content.ContentValues
import android.database.Cursor
import android.database.MatrixCursor
import android.net.Uri
import android.os.Bundle
import org.json.JSONObject

class OdometerProvider : ContentProvider() {
    private companion object { const val MAX_ODOMETER_MI = 2_000_000.0 }

    override fun onCreate() = true

    /** The last real run's car: database folder and profile id (also after the recorder stopped or the process restarted). */
    private fun lastCar(): Pair<String, String> {
        val s = AppSettings.of(context!!)
        return Pair(AppState.folder.ifEmpty { s.lastFolder }, if (AppState.vehicle.isNotEmpty()) AppState.vehicle else s.lastDialect)
    }

    override fun query(uri: Uri, projection: Array<String>?, selection: String?, args: Array<String>?, sort: String?): Cursor {
        if (uri.lastPathSegment == "estimate") {
            // The guessed odometer for the last car: the newest odometer read from the car or typed in, plus the distance driven
            // since from the recorded speed (mobile.OdometerInfo). at_ms is now: the guess is for this moment. No row: no base.
            val c = MatrixCursor(arrayOf("miles", "at_ms", "kind", "base_ms", "driven_mi", "approx", "vehicle"))
            val (folder, car) = lastCar()
            if (folder.isEmpty() || AppState.simulated) return c
            try {
                val j = JSONObject(mobile.Mobile.odometerInfo(java.io.File(context!!.filesDir, folder).path))
                if (j.getString("kind") != "none")
                    c.addRow(arrayOf<Any>(j.getDouble("estimate_mi"), System.currentTimeMillis(), j.getString("kind"), j.getLong("base_ms"),
                        j.getDouble("driven_mi"), if (j.getBoolean("approx")) 1 else 0, car))
            } catch (e: Exception) { AppState.add("estimate: $e") }
            return c
        }
        val c = MatrixCursor(arrayOf("miles", "at_ms"))
        val odo = try {
            AppState.engine?.statusJSON()?.let { JSONObject(it).getJSONObject("latest").optJSONObject("odometer") }
        } catch (e: Exception) {
            null
        }
        if (odo != null) c.addRow(arrayOf<Any>(odo.getDouble("value"), odo.getLong("at_ms")))
        return c
    }

    override fun call(method: String, arg: String?, extras: Bundle?): Bundle? {
        if (method == "status") {
            // What triplog needs to say why there is no odometer: is the logger recording, which car, simulated.
            return Bundle().apply {
                putBoolean("recording", AppState.engine != null)
                putString("vehicle", AppState.vehicle)
                putString("car_name", AppState.carName) // the garage's name for the car (nickname if any), for a triplog car with no chip of its own
                putBoolean("simulated", AppState.simulated)
                putString("last_vehicle", lastCar().second) // the car of the last real run, for the estimate
            }
        }
        if (method == "set_odometer") {
            // triplog saved an odometer the driver typed: keep it as the logger's anchor (the marker "odometer typed: N mi"), so the
            // estimate carries on from it. A reading outside 0 to 2,000,000 mi (or not a number) is refused. Needs a running recorder (the marker goes in its database); ok=false otherwise.
            val e = AppState.engine
            val mi = arg?.toDoubleOrNull()
            // A reading that is not a plausible odometer (NaN, infinity, negative, absurdly large) is refused, not rounded into the anchor.
            if (e == null || mi == null || !mi.isFinite() || mi < 0 || mi > MAX_ODOMETER_MI || AppState.simulated) return Bundle().apply { putBoolean("ok", false) }
            return try { e.setOdometer(Math.round(mi)); Bundle().apply { putBoolean("ok", true) } } catch (x: Exception) { Bundle().apply { putBoolean("ok", false) } }
        }
        if (method != "read_now") return null
        val e = AppState.engine
        e?.readOdometerNow()
        return Bundle().apply { putBoolean("ok", e != null) }
    }

    override fun getType(uri: Uri) = "vnd.android.cursor.item/vnd.obdx.odometer"
    override fun insert(uri: Uri, values: ContentValues?): Uri? = null
    override fun delete(uri: Uri, selection: String?, args: Array<String>?) = 0
    override fun update(uri: Uri, values: ContentValues?, selection: String?, args: Array<String>?) = 0
}
