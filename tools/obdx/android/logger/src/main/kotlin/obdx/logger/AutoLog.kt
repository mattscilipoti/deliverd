// AutoLog.kt: a plain text file (autostart.log in the app's files folder) that records every decision about starting
// the recorder by itself: the adapter appearing and leaving, the VIN read and each retry, a hold-off and why, Start and
// Stop pressed by the person. The app's on-screen log is lost when the process dies and a start that never happened
// leaves nothing in the database, so this file is how a missed start is explained afterwards. Read it over adb:
//   adb shell run-as obdx.logger cat files/autostart.log
// Each time is given in the phone's zone and in Z (UTC), see Clock. The file is cut to its newest half when it passes 200 KB.
package obdx.logger

import android.content.Context
import java.io.File

object AutoLog {
    private const val NAME = "autostart.log"
    private const val MAX = 200_000

    /** The log's lines, newest first, at most [max] of them (a long file is cut to its newest lines). Blank lines are dropped. */
    fun newestFirst(text: String, max: Int = 400): List<String> = text.lines().filter { it.isNotBlank() }.asReversed().take(max)

    /** The file as a list of lines, newest first; empty when there is none yet. */
    fun read(ctx: Context, max: Int = 400): List<String> = try {
        val f = File(ctx.filesDir, NAME)
        if (f.exists()) newestFirst(f.readText(), max) else emptyList()
    } catch (e: Exception) { listOf("could not read $NAME: $e") }

    @Synchronized
    fun add(ctx: Context, what: String) {
        try {
            val f = File(ctx.filesDir, NAME)
            if (f.length() > MAX) f.writeText(f.readText().takeLast(MAX / 2).substringAfter('\n'))
            f.appendText("${Clock.full()}  $what\n")
        } catch (e: Exception) { /* the log must never break a start */ }
    }
}
