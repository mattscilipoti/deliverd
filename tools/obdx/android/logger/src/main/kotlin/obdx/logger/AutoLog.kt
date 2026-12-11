// AutoLog.kt: a plain text file (autostart.log in the app's files folder) that records every decision about starting
// the recorder by itself: the adapter appearing and leaving, the VIN read and each retry, a hold-off and why, Start and
// Stop pressed by the person. The app's on-screen log is lost when the process dies and a start that never happened
// leaves nothing in the database, so this file is how a missed start is explained afterwards. Read it over adb:
//   adb shell run-as obdx.logger cat files/autostart.log
// Times are UTC. The file is cut to its newest half when it passes 200 KB.
package obdx.logger

import android.content.Context
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone

object AutoLog {
    private const val NAME = "autostart.log"
    private const val MAX = 200_000

    @Synchronized
    fun add(ctx: Context, what: String) {
        try {
            val f = File(ctx.filesDir, NAME)
            if (f.length() > MAX) f.writeText(f.readText().takeLast(MAX / 2).substringAfter('\n'))
            val t = SimpleDateFormat("yyyy-MM-dd HH:mm:ss", Locale.US).apply { timeZone = TimeZone.getTimeZone("UTC") }.format(Date())
            f.appendText("$t  $what\n")
        } catch (e: Exception) { /* the log must never break a start */ }
    }
}
