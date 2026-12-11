// StartRules.kt: the decisions about starting and stopping the recorder, as plain Kotlin with no Android in it, so they can be
// tested on the laptop (src/test). AppState and AdapterPresenceService ask these and act on the answer; they hold no state of
// their own beyond what is passed in. Two parts:
//   StartGate    which start may run: one at a time, and a Stop makes any start still working stale (its engine is thrown away).
//   AdapterRules what the adapter appearing or disappearing means: start, ignore (a start is under way, a Stop is being honoured), or stop.
package obdx.logger

/** Generation numbers for starts. A Stop bumps the generation; a start that began under an older number must not publish its engine. */
class StartGate {
    @Volatile var gen = 0 // bumped by every stop
        private set
    @Volatile var working = -1 // the generation of the start thread that is working (reading the VIN, connecting), or -1
        private set

    /** A start is under way. */
    val starting get() = working >= 0

    /** May a start begin now? Not while an engine runs, nor while a start of the current generation is working (a second Start
     *  beside it); one after a Stop may, even if the stale one has not finished. Returns the generation to start under, or null. */
    fun begin(engineRunning: Boolean): Int? {
        if (engineRunning || working == gen) return null
        working = gen
        return gen
    }

    /** The start thread of generation g is done (started, failed or abandoned). Clears only its own mark. */
    fun finish(g: Int) { if (working == g) working = -1 }

    /** A Stop: every start under way becomes stale. */
    fun stop() { gen++ }

    /** May a start of generation g publish its engine? Only if no Stop came since it began. */
    fun current(g: Int) = g == gen
}

object AdapterRules {
    /** How long the adapter must stay away after a Stop before its next appearance counts as a new trip (flaps seen: 1 to 10 s). */
    const val HOLD_MS = 60_000L

    /** The hold-off saved by a Stop: when it was set, whether the adapter was in range then, and when the adapter last went away (0: never). */
    data class Hold(val heldMs: Long = 0, val heldInRange: Boolean = false, val goneMs: Long = 0)

    sealed interface Appeared {
        /** A start is already under way (a second event a second later): nothing to do. */
        object StartUnderWay : Appeared
        /** The recorder already runs: only look now. */
        object AlreadyRunning : Appeared
        /** Start the recorder. [clearHold]: a hold-off was there and is now over (or was left by an older build) and must be cleared first. */
        data class Start(val clearHold: Boolean, val droppedOld: Boolean) : Appeared
        /** Do not start: the person pressed Stop and the adapter has been away [awayS] s of the [HOLD_MS] needed. */
        data class Held(val awayS: Long) : Appeared
    }

    fun onAppeared(running: Boolean, starting: Boolean, hold: Hold, now: Long): Appeared {
        if (starting) return Appeared.StartUnderWay
        if (running) return Appeared.AlreadyRunning
        if (hold.heldMs <= 0) return Appeared.Start(clearHold = false, droppedOld = false)
        // A hold set while the adapter was out of range (or by an older build) guards against nothing: its appearing is the car starting again.
        if (!hold.heldInRange) return Appeared.Start(clearHold = true, droppedOld = true)
        val away = hold.goneMs > hold.heldMs
        if (away && now - hold.goneMs >= HOLD_MS) return Appeared.Start(clearHold = true, droppedOld = false)
        return Appeared.Held(if (away) (now - hold.goneMs) / 1000 else 0)
    }

    /** Should a Stop set a hold-off? Only while the adapter is in range (the last thing Android said is not "disappeared"):
     *  the hold only guards against flapping, and an adapter already away appearing again is the next trip. */
    fun holdAfterStop(lastEvent: String?) = lastEvent != "disappeared"

    enum class Disappeared {
        /** The run was started by the person (or nothing was started by the adapter): leave it. */
        Leave,
        /** The saved flag says the adapter started a run, but no recorder is alive in this process (it was killed): clear the flag, stop nothing. */
        DropStaleFlag,
        /** The adapter started the run and it is alive: stop it. */
        Stop,
    }

    fun onDisappeared(startedByAdapter: Boolean, recorderAlive: Boolean): Disappeared = when {
        !startedByAdapter -> Disappeared.Leave
        !recorderAlive -> Disappeared.DropStaleFlag
        else -> Disappeared.Stop
    }
}
