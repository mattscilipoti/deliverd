// Clock.kt: every time the app shows is given twice, in the phone's own time zone and in Z (UTC), because the database,
// the notes and the laptop use UTC and the person lives in local time. One place, so no screen shows only one of them.
package obdx.logger

import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone

object Clock {
    private fun f(pattern: String, utc: Boolean) = SimpleDateFormat(pattern, Locale.US).apply { if (utc) timeZone = TimeZone.getTimeZone("UTC") }

    /** "21:42:13 (02:42:13Z)" */
    fun hms(ms: Long = System.currentTimeMillis()): String = f("HH:mm:ss", false).format(Date(ms)) + " (" + f("HH:mm:ss", true).format(Date(ms)) + "Z)"

    /** "21:42 (02:42Z)" */
    fun hm(ms: Long = System.currentTimeMillis()): String = f("HH:mm", false).format(Date(ms)) + " (" + f("HH:mm", true).format(Date(ms)) + "Z)"

    /** "Dec 10 21:42 (Dec 11 02:42Z)": the day is given twice because the two zones can be on different days. */
    fun dayHm(ms: Long): String = f("MMM d HH:mm", false).format(Date(ms)) + " (" + f("MMM d HH:mm", true).format(Date(ms)) + "Z)"

    /** An ISO instant such as "2026-12-11T18:05:17Z" (BuildConfig.APP_BUILT) as "Dec 11 13:05 (Dec 11 18:05Z)"; the text itself if it does not parse. */
    fun iso(instant: String): String = try { dayHm(java.time.Instant.parse(instant).toEpochMilli()) } catch (e: Exception) { instant }

    /** "2026-12-10 21:42:13 EST = 2026-12-11 02:42:13Z", for the text file. */
    fun full(ms: Long = System.currentTimeMillis()): String =
        f("yyyy-MM-dd HH:mm:ss z", false).format(Date(ms)) + " = " + f("yyyy-MM-dd HH:mm:ss", true).format(Date(ms)) + "Z"
}
