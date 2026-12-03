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
    class LoggerStatus(val recording: Boolean, val vehicle: String, val simulated: Boolean)

    fun status(ctx: Context): LoggerStatus? = try {
        ctx.contentResolver.call(base, "status", null, null)?.let { LoggerStatus(it.getBoolean("recording"), it.getString("vehicle") ?: "", it.getBoolean("simulated")) }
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
