// OdometerProvider.kt: read-only ContentProvider that hands the latest odometer reading to the triplog app on
// the same phone (content://obdx.logger.odometer/latest, columns miles and at_ms). The adapter takes one
// Bluetooth connection and this app owns it, so triplog asks here instead of connecting. No rows when the
// recorder is not running or has not read the odometer yet. call("read_now") asks the engine for one fresh read
// (it shows up in the next query about 5 s later; ok=false when the recorder is not running). call("status")
// says whether it is recording, for which car (profile id) and whether that is the simulated car. Nothing else is exposed.
package obdx.logger

import android.content.ContentProvider
import android.content.ContentValues
import android.database.Cursor
import android.database.MatrixCursor
import android.net.Uri
import android.os.Bundle
import org.json.JSONObject

class OdometerProvider : ContentProvider() {
    override fun onCreate() = true

    override fun query(uri: Uri, projection: Array<String>?, selection: String?, args: Array<String>?, sort: String?): Cursor {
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
                putBoolean("simulated", AppState.simulated)
            }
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
