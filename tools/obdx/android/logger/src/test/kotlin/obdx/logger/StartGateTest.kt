package obdx.logger

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

// The start race (README checklist (a)): Start, Stop, Start again at once must never give two recorders.
class StartGateTest {
    @Test fun aFirstStartMayBegin() {
        val g = StartGate()
        assertEquals(0, g.begin(engineRunning = false))
        assertTrue(g.starting)
    }

    @Test fun aSecondStartBesideTheFirstIsRefused() {
        val g = StartGate()
        assertNotNull(g.begin(false))
        assertNull("a second start while the first works", g.begin(false))
    }

    @Test fun noStartWhileAnEngineRuns() {
        assertNull(StartGate().begin(engineRunning = true))
    }

    @Test fun finishAllowsTheNextStartButOnlyForItsOwnMark() {
        val g = StartGate()
        val first = g.begin(false)!!
        g.finish(first)
        assertFalse(g.starting)
        assertNotNull(g.begin(false))
        g.finish(first + 99) // somebody else's number: leaves the working mark alone
        assertTrue(g.starting)
    }

    @Test fun aStopMakesTheStartUnderWayStale() {
        val g = StartGate()
        val first = g.begin(false)!!
        assertTrue(g.current(first))
        g.stop()
        assertFalse("a start that began before the Stop must not publish its engine", g.current(first))
    }

    // Start, Stop, Start at once: the first start thread is still working (reading the VIN) when the second begins.
    @Test fun startStopStartAtOnceGivesOneLiveStart() {
        val g = StartGate()
        val first = g.begin(false)!!
        g.stop()
        val second = g.begin(false)
        assertNotNull("a Start after a Stop may begin even though the stale one has not finished", second)
        assertFalse(g.current(first))
        assertTrue(g.current(second!!))
        // the stale one finishing must not clear the live one's mark
        g.finish(first)
        assertTrue(g.starting)
        assertNull("still only one start at a time", g.begin(false))
    }

    @Test fun stopWithNothingStartingIsHarmless() {
        val g = StartGate()
        g.stop(); g.stop()
        assertNotNull(g.begin(false))
    }
}
