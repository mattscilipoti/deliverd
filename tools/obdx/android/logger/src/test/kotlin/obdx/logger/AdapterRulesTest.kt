package obdx.logger

import obdx.logger.AdapterRules.Appeared
import obdx.logger.AdapterRules.Disappeared
import obdx.logger.AdapterRules.Hold
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

// What the adapter appearing and disappearing means (README checklist (b)), and the hold-off after a Stop.
class AdapterRulesTest {
    private val now = 1_000_000_000L
    private fun appeared(hold: Hold = Hold(), running: Boolean = false, starting: Boolean = false) = AdapterRules.onAppeared(running, starting, hold, now)

    @Test fun anAdapterWithNoHoldStartsTheRecorder() = assertEquals(Appeared.Start(clearHold = false, droppedOld = false), appeared())

    @Test fun aSecondAppearanceDuringAStartDoesNothing() = assertEquals(Appeared.StartUnderWay, appeared(starting = true))

    @Test fun aRunningRecorderIsNotStartedAgain() = assertEquals(Appeared.AlreadyRunning, appeared(running = true))

    @Test fun startingWinsOverRunningAndTheHold() {
        assertEquals(Appeared.StartUnderWay, appeared(Hold(now - 1000, true, 0), running = true, starting = true))
    }

    @Test fun aStopWithTheAdapterInRangeHoldsTheNextAppearance() {
        // Stop pressed 5 s ago, the adapter never went away: a flap, ignored.
        assertEquals(Appeared.Held(0), appeared(Hold(heldMs = now - 5_000, heldInRange = true, goneMs = 0)))
    }

    @Test fun aHoldIsStillOnWhenTheAdapterWasAwayTooShort() {
        // Stop at now-100 s; gone at now-30 s: away 30 s of the 60 needed.
        assertEquals(Appeared.Held(30), appeared(Hold(now - 100_000, true, now - 30_000)))
    }

    @Test fun aHoldEndsOnceTheAdapterWasAwayLongEnough() {
        assertEquals(Appeared.Start(clearHold = true, droppedOld = false), appeared(Hold(now - 200_000, true, now - 60_000)))
        assertEquals(Appeared.Start(clearHold = true, droppedOld = false), appeared(Hold(now - 200_000, true, now - 61_000)))
    }

    @Test fun anAwayTimeFromBeforeTheStopDoesNotCount() {
        // The adapter went away at now-300 s, then came back, then Stop at now-100 s: it has not been away since the Stop.
        assertEquals(Appeared.Held(0), appeared(Hold(now - 100_000, true, now - 300_000)))
    }

    @Test fun aHoldFromAnOlderBuildOrSetOutOfRangeIsDropped() {
        assertEquals(Appeared.Start(clearHold = true, droppedOld = true), appeared(Hold(now - 5_000, false, 0)))
    }

    @Test fun aStopWithTheAdapterInRangeSetsAHold() = assertTrue(AdapterRules.holdAfterStop("appeared"))

    @Test fun aStopWithNoEventYetSetsAHold() = assertTrue(AdapterRules.holdAfterStop(null))

    @Test fun aStopWithTheAdapterAlreadyAwaySetsNoHold() = assertFalse(AdapterRules.holdAfterStop("disappeared"))

    @Test fun theHoldIsSixtySeconds() = assertEquals(60_000L, AdapterRules.HOLD_MS)

    // (b) auto start, Stop, Start by hand, then the adapter leaves: the run keeps going.
    @Test fun aRunStartedByHandIsNotStoppedWhenTheAdapterLeaves() {
        assertEquals(Disappeared.Leave, AdapterRules.onDisappeared(startedByAdapter = false, recorderAlive = true))
    }

    @Test fun aRunTheAdapterStartedIsStoppedWhenItLeaves() {
        assertEquals(Disappeared.Stop, AdapterRules.onDisappeared(startedByAdapter = true, recorderAlive = true))
    }

    @Test fun aStaleFlagWithNoRecorderIsDroppedNotActedOn() {
        assertEquals(Disappeared.DropStaleFlag, AdapterRules.onDisappeared(startedByAdapter = true, recorderAlive = false))
    }

    @Test fun nothingStartedAndNothingRunningLeavesThingsAlone() {
        assertEquals(Disappeared.Leave, AdapterRules.onDisappeared(startedByAdapter = false, recorderAlive = false))
    }
}
