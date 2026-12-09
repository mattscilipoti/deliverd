// OdoSource.kt: the odometer from the obdx logger app on the same phone, through its ContentProvider. The
// adapter takes one Bluetooth connection and the logger owns it, so triplog asks instead of connecting. Any
// failure (logger not installed, not recording, no reading yet) is just "no reading": the field stays blank.
package triplog.phone

import android.content.Context
import android.net.Uri

class OdoReading(val miles: Double, val atMs: Long) {
    val ageMs get() = System.currentTimeMillis() - atMs
}

object OdoSource {
    // A reading older than this is not used for an entry: the logger reads the odometer about every ten minutes,
    // so this keeps a stale value (miles behind) out of the log. Blank is honest; stale is not.
    const val MAX_AGE_MS = 12 * 60_000L

    // A reading this fresh is used as it is; an older one is replaced by asking for a new read (requestRead).
    const val FRESH_MS = 15_000L

    private val base = Uri.parse("content://obdx.logger.odometer")
    private val uri = Uri.parse("content://obdx.logger.odometer/latest")

    /** Asks the logger's engine for one fresh read (it arrives about 5 s later). False: the logger is not there or not recording. */
    fun requestRead(ctx: Context): Boolean = try {
        ctx.contentResolver.call(base, "read_now", null, null)?.getBoolean("ok") ?: false
    } catch (e: Exception) {
        false
    }

    /** What the logger is doing, to say why there is no reading. Null: the logger is not installed or did not answer. */
    class LoggerStatus(val recording: Boolean, val vehicle: String, val simulated: Boolean, val lastVehicle: String)

    /** The logger's guess: the newest odometer read or typed (base) plus the distance driven since. kind: "read" or "typed". */
    class Estimate(val miles: Double, val kind: String, val baseMs: Long, val drivenMi: Double, val approx: Boolean, val vehicle: String)

    private val estUri = Uri.parse("content://obdx.logger.odometer/estimate")

    /** The guess for the logger's last car, or null (no base reading yet, logger not installed). */
    fun estimate(ctx: Context): Estimate? = try {
        ctx.contentResolver.query(estUri, null, null, null, null)?.use { c ->
            if (!c.moveToFirst()) return null
            Estimate(c.getDouble(c.getColumnIndexOrThrow("miles")), c.getString(c.getColumnIndexOrThrow("kind")), c.getLong(c.getColumnIndexOrThrow("base_ms")),
                c.getDouble(c.getColumnIndexOrThrow("driven_mi")), c.getInt(c.getColumnIndexOrThrow("approx")) == 1, c.getString(c.getColumnIndexOrThrow("vehicle")))
        }
    } catch (e: Exception) {
        null
    }

    /** Tells the logger the odometer the driver typed, to anchor its guess. False: not recording, or no logger. */
    fun setOdometer(ctx: Context, miles: Double): Boolean = try {
        ctx.contentResolver.call(base, "set_odometer", miles.toString(), null)?.getBoolean("ok") ?: false
    } catch (e: Exception) {
        false
    }

    fun status(ctx: Context): LoggerStatus? = try {
        ctx.contentResolver.call(base, "status", null, null)?.let { LoggerStatus(it.getBoolean("recording"), it.getString("vehicle") ?: "", it.getBoolean("simulated"), it.getString("last_vehicle") ?: "") }
    } catch (e: Exception) {
        null
    }

    fun read(ctx: Context): OdoReading? = try {
        ctx.contentResolver.query(uri, arrayOf("miles", "at_ms"), null, null, null)?.use { c ->
            if (!c.moveToFirst()) return null
            val at = c.getLong(1)
            OdoReading(c.getDouble(0), at)
        }
    } catch (e: Exception) {
        null
    }
}
