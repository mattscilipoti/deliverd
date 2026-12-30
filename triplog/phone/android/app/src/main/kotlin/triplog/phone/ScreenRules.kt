// ScreenRules.kt: the rules behind the main screen that need no Android: which fields an action shows, how typed
// numbers and times are read, when the odometer is fresh, what to say when there is none. Kept here, apart from
// MainActivity, so plain unit tests can run them (app/src/test).
package triplog.phone

import java.util.Calendar
import java.util.Locale
import java.util.TimeZone

/** The fields of the review panel. */
enum class Field { TIME, ODO, VENDOR, PAY, EXP_KIND, EXP_AMOUNT, REASON, NOTE }

/** What the obdx logger says it is doing (its `status` call). */
class LoggerStatus(val recording: Boolean, val vehicle: String, val simulated: Boolean, val lastVehicle: String, val carName: String = "")

/** The logger's guess: the newest odometer read or typed (base) plus the distance driven since. kind: "read" or "typed". */
class Estimate(val miles: Double, val kind: String, val baseMs: Long, val drivenMi: Double, val approx: Boolean, val vehicle: String)

object ScreenRules {
    /** The warning when more than one shift is open; "" otherwise. */
    fun openShiftsWarning(open: Int) = if (open > 1) "⚠ $open shifts are open. Showing the one with your latest entry; see History." else ""

    /** A list line's action with the carrier's initial before it ("WS P"); the action alone when there is no carrier. */
    fun withCarrier(carrier: String, action: String) = if (carrier.isEmpty()) action else "$carrier $action"

    /** A reading older than this is not used for an entry: the logger reads about every ten minutes. Blank is honest; stale is not. */
    const val MAX_AGE_MS = 12 * 60_000L

    /** A reading this fresh is used as it is; an older one is replaced by asking for a new read. */
    const val FRESH_MS = 15_000L

    /** How long a draft waits for the read it asked for before it gives up. */
    const val WAIT_MS = 25_000L

    /** The fields the panel shows for an action, in the order the voice walk visits them. */
    fun fieldsFor(action: String): List<Field> = buildList {
        add(Field.VENDOR); add(Field.ODO); add(Field.TIME) // most likely to need a change first: the time is nearly always the tap's own
        when (action) {
            "pickup" -> add(Field.PAY)
            "delivery" -> { add(Field.EXP_KIND); add(Field.EXP_AMOUNT) }
            "cancel" -> add(Field.REASON)
        }
        add(Field.NOTE)
    }

    // Text that goes into a box is read back by parseOdo and cents with a dot, so it is always written with a dot
    // (Locale.US), whatever language the phone is set to. A comma there would read as a thousands separator.

    /** A whole number without ".0", else one decimal: 1234.0 is "1234", 1234.5 is "1234.5". */
    fun fmtOdo(v: Double): String = if (v == Math.floor(v)) "%.0f".format(Locale.US, v) else "%.1f".format(Locale.US, v)

    /** The number in a box, or NaN when it is empty or not a number (a blank stays blank). Commas are ignored. */
    fun parseOdo(text: String): Double = text.replace(",", "").trim().toDoubleOrNull() ?: Double.NaN

    /** Dollars typed in a box as whole cents; empty or not a number is 0. */
    fun cents(text: String): Long = Math.round((text.toDoubleOrNull() ?: 0.0) * 100)

    fun centsText(c: Long): String = "%.2f".format(Locale.US, c / 100.0)

    /**
     * "H:mm" or "HHmm" on the day of [day]; a time more than a minute ahead of [now] is taken as yesterday's.
     * Null: not a time.
     */
    fun parseTime(text: String, day: Long, now: Long = System.currentTimeMillis(), zone: TimeZone = TimeZone.getDefault()): Long? {
        val m = Regex("^(\\d{1,2}):?(\\d{2})$").matchEntire(text.trim()) ?: return null
        val h = m.groupValues[1].toInt(); val mi = m.groupValues[2].toInt()
        if (h > 23 || mi > 59) return null
        val c = Calendar.getInstance(zone).apply {
            timeInMillis = day; set(Calendar.HOUR_OF_DAY, h); set(Calendar.MINUTE, mi); set(Calendar.SECOND, 0); set(Calendar.MILLISECOND, 0)
        }
        if (c.timeInMillis > now + 60_000) c.add(Calendar.DAY_OF_YEAR, -1)
        return c.timeInMillis
    }

    /** Whether a reading is fresh enough to use as it is. */
    fun isFresh(ageMs: Long) = ageMs <= FRESH_MS

    /** Whether a reading taken at [readAtMs] answers a draft tapped at [tapMs] (it must be taken after the tap). */
    fun answersTap(readAtMs: Long, tapMs: Long) = readAtMs >= tapMs

    /** Whether a draft that asked for a read at [tapMs] should give up at [nowMs]. */
    fun waitExpired(nowMs: Long, tapMs: Long) = nowMs - tapMs > WAIT_MS

    /**
     * Why there is no odometer from the logger for [vehicle], or null when there should be one.
     * [vehicles] pairs each car's short name with the logger's id for it.
     */
    fun whyNoOdo(st: LoggerStatus?, vehicle: String, vehicles: List<Pair<String, String>>): String? {
        if (st == null) return "The obdx logger did not answer (is it installed?): type the odometer"
        if (!st.recording) return "The obdx logger is not recording: start it for $vehicle, or type the odometer"
        if (st.simulated) return "The logger is on its simulated car: type the odometer"
        val want = vehicles.firstOrNull { it.first == vehicle }?.second?.takeIf { it.isNotEmpty() }
        val has = vehicles.firstOrNull { it.second == st.vehicle && it.second.isNotEmpty() }?.first ?: st.vehicle
        if (want != null && st.vehicle != want) return "The logger is recording $has, not $vehicle: stop it and start it for $vehicle, or type the odometer"
        if (vehicle == OTHER) return "No odometer source for this car yet: type it"
        if (vehicle == "Miata" || vehicle == "Elantra" || vehicle == "Buick") return "The $vehicle has no odometer source yet: type it"
        return null
    }

    /**
     * The car the logger is recording right now, as the short name in [vehicles] (name to logger id), or null: the logger
     * did not answer, is not recording or is on its simulated car. A car triplog has no chip for is [OTHER].
     */
    fun autoCar(st: LoggerStatus?, vehicles: List<Pair<String, String>>): String? {
        if (st == null || !st.recording || st.simulated || st.vehicle.isEmpty()) return null
        return vehicles.firstOrNull { it.second == st.vehicle && it.second.isNotEmpty() }?.first ?: OTHER
    }

    /** The chip for a car without one of its own; the shift is written with the logger's name for the car when there is one. */
    const val OTHER = "Other"

    /** What is written on the shift for the chip [chip]: for [OTHER], the car's own name when known. */
    fun shiftCar(chip: String, otherName: String): String = if (chip == OTHER && otherName.isNotBlank()) otherName.trim() else chip

    /**
     * The logger's id for the car on chip [chip]: its own, or, for [OTHER], the car the logger is recording right now (null when it is
     * not, or the chip has none). It is what an estimate's car must equal to belong to the chosen car.
     */
    fun loggerIdFor(chip: String, st: LoggerStatus?, vehicles: List<Pair<String, String>>): String? =
        if (chip == OTHER) st?.takeIf { it.recording && !it.simulated }?.vehicle?.takeIf { it.isNotEmpty() }
        else vehicles.firstOrNull { it.first == chip }?.second?.takeIf { it.isNotEmpty() }

    /** The chip a shift's car belongs on: its own, or [OTHER] for a name no chip has. */
    fun chipFor(shiftCar: String, vehicles: List<Pair<String, String>>): String? =
        if (shiftCar.isEmpty()) null else if (vehicles.any { it.first == shiftCar }) shiftCar else OTHER

    /** The line under the odometer box when nothing arrived and there is no estimate. [why] is from [whyNoOdo]. */
    fun noOdoMessage(why: String?): String =
        (why ?: "No odometer from the logger") +
            (if (why != null && why.contains("no odometer source")) ". Type it once: the logger then guesses from it" else ": type one, or save without")

    /** The line under the odometer box when the logger's estimate fills it. [clock] formats a time as the screen does. */
    fun estimateText(e: Estimate, clock: (Long) -> String): String {
        val who = if (e.kind == "typed") "typed" else "read from the car"
        val shown = fmtOdo(Math.round(e.miles).toDouble())
        return "ESTIMATED $shown: $who ${fmtOdo(e.miles - e.drivenMi)} at ${clock(e.baseMs)}, plus ${"%.1f".format(Locale.US, e.drivenMi)} mi driven since (from recorded speed). Change it to the real reading if you can."
    }
}
