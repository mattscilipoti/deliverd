package obdx.logger

import java.util.TimeZone
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Test

// Every time shown is given in the phone's zone and in Z. 2026-12-11 02:42:13Z is 21:42:13 on Dec 10 in New York.
class ClockTest {
    private val saved = TimeZone.getDefault()
    private val t = 1796956933000L // 2026-12-11T02:42:13Z

    @Before fun zone() = TimeZone.setDefault(TimeZone.getTimeZone("America/New_York"))
    @After fun restore() = TimeZone.setDefault(saved)

    @Test fun hms() = assertEquals("21:42:13 (02:42:13Z)", Clock.hms(t))
    @Test fun hm() = assertEquals("21:42 (02:42Z)", Clock.hm(t))
    @Test fun dayIsGivenTwiceBecauseTheZonesDiffer() = assertEquals("Dec 10 21:42 (Dec 11 02:42Z)", Clock.dayHm(t))
    @Test fun fullForTheLogFile() = assertEquals("2026-12-10 21:42:13 EST = 2026-12-11 02:42:13Z", Clock.full(t))

    @Test fun anIsoInstantShowsBothZones() = assertEquals("Dec 10 21:42 (Dec 11 02:42Z)", Clock.iso("2026-12-11T02:42:13Z"))
    @Test fun anIsoInstantThatDoesNotParseIsShownAsIs() = assertEquals("unknown", Clock.iso("unknown"))
}
