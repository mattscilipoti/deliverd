// Tests for ScreenRules: the field lists, number and time reading, odometer freshness and the wording when
// there is no odometer. Plain JVM tests; no Android.
package triplog.phone

import java.util.Calendar
import java.util.Locale
import java.util.TimeZone
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.After
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class ScreenRulesTest {
    private val utc = TimeZone.getTimeZone("UTC")
    private lateinit var savedLocale: Locale

    // The suite runs under a comma-decimal locale: text for a box must still come out with a dot.
    @Before fun useGerman() { savedLocale = Locale.getDefault(); Locale.setDefault(Locale.GERMANY) }
    @After fun restoreLocale() { Locale.setDefault(savedLocale) }
    private fun at(h: Int, m: Int, day: Int = 10): Long = Calendar.getInstance(utc).apply {
        clear(); set(2026, Calendar.DECEMBER, day, h, m, 0)
    }.timeInMillis

    // ---- fields per action ----

    @Test fun everyActionStartsWithTimeOdometerVendorAndEndsWithNote() {
        for (a in listOf("pickup", "delivery", "cancel", "break", "gas", "home", "anything")) {
            val f = ScreenRules.fieldsFor(a)
            assertEquals(listOf(Field.VENDOR, Field.ODO, Field.TIME), f.take(3))
            assertEquals(Field.NOTE, f.last())
        }
    }

    @Test fun eachActionAddsItsOwnFields() {
        assertEquals(listOf(Field.PAY), ScreenRules.fieldsFor("pickup").filter { it == Field.PAY })
        assertEquals(listOf(Field.EXP_KIND, Field.EXP_AMOUNT), ScreenRules.fieldsFor("delivery").filter { it == Field.EXP_KIND || it == Field.EXP_AMOUNT })
        assertEquals(listOf(Field.REASON), ScreenRules.fieldsFor("cancel").filter { it == Field.REASON })
        assertEquals(4, ScreenRules.fieldsFor("break").size) // vendor, odometer, time, note
    }

    @Test fun payOnlyOnAPickupAndReasonOnlyOnACancel() {
        assertFalse(Field.PAY in ScreenRules.fieldsFor("delivery"))
        assertFalse(Field.REASON in ScreenRules.fieldsFor("pickup"))
        assertFalse(Field.EXP_AMOUNT in ScreenRules.fieldsFor("pickup"))
    }

    // ---- numbers ----

    @Test fun odometerShowsWholeNumbersWithoutADecimal() {
        assertEquals("1234", ScreenRules.fmtOdo(1234.0))
        assertEquals("1234.5", ScreenRules.fmtOdo(1234.5))
        assertEquals("0", ScreenRules.fmtOdo(0.0))
    }

    @Test fun odometerTextIsReadWithCommasAndSpaces() {
        assertEquals(12345.6, ScreenRules.parseOdo(" 12,345.6 "), 0.0)
        assertEquals(88000.0, ScreenRules.parseOdo("88000"), 0.0)
    }

    @Test fun aBlankOrBadOdometerIsNaNNotZero() {
        assertTrue(ScreenRules.parseOdo("").isNaN())
        assertTrue(ScreenRules.parseOdo("  ").isNaN())
        assertTrue(ScreenRules.parseOdo("abc").isNaN())
    }

    @Test fun dollarsBecomeCents() {
        assertEquals(725L, ScreenRules.cents("7.25"))
        assertEquals(700L, ScreenRules.cents("7"))
        assertEquals(0L, ScreenRules.cents(""))
        assertEquals(0L, ScreenRules.cents("abc"))
        assertEquals(1999L, ScreenRules.cents("19.99")) // floating point must not give 1998
    }

    @Test fun textForABoxRoundTripsInACommaLocale() {
        assertEquals("Locale.GERMANY is set by the fixture", ",", java.text.DecimalFormatSymbols.getInstance().decimalSeparator.toString())
        assertEquals(725L, ScreenRules.cents(ScreenRules.centsText(725)))
        assertEquals(1234.5, ScreenRules.parseOdo(ScreenRules.fmtOdo(1234.5)), 0.0)
        assertEquals(88000.0, ScreenRules.parseOdo(ScreenRules.fmtOdo(88000.0)), 0.0)
    }

    @Test fun centsBecomeDollarsWithTwoDecimals() {
        assertEquals("7.25", ScreenRules.centsText(725))
        assertEquals("0.05", ScreenRules.centsText(5))
        assertEquals("12.00", ScreenRules.centsText(1200))
    }

    // ---- time ----

    @Test fun timeIsReadWithOrWithoutAColon() {
        val day = at(9, 0)
        val now = at(23, 0)
        assertEquals(at(14, 5), ScreenRules.parseTime("14:05", day, now, utc))
        assertEquals(at(14, 5), ScreenRules.parseTime("1405", day, now, utc))
        assertEquals(at(9, 5), ScreenRules.parseTime("9:05", day, now, utc))
        assertEquals(at(14, 5), ScreenRules.parseTime(" 14:05 ", day, now, utc))
    }

    @Test fun notATimeIsNull() {
        val day = at(9, 0)
        for (bad in listOf("", "noon", "25:00", "12:60", "1:5", "12345", "12:5x")) {
            assertNull("\"$bad\"", ScreenRules.parseTime(bad, day, at(23, 0), utc))
        }
    }

    @Test fun aTimeAheadOfNowIsYesterday() {
        val day = at(0, 30) // the tap was at half past midnight
        val now = at(0, 30)
        assertEquals(at(23, 50, day = 9), ScreenRules.parseTime("23:50", day, now, utc))
    }

    @Test fun aMinuteAheadIsStillToday() {
        val now = at(12, 0)
        assertEquals(at(12, 1), ScreenRules.parseTime("12:01", now, now, utc)) // within the minute of slack
        assertEquals(at(12, 2, day = 9), ScreenRules.parseTime("12:02", now, now, utc))
    }

    // ---- when an odometer reading is usable ----

    @Test fun aReadingIsFreshForFifteenSeconds() {
        assertTrue(ScreenRules.isFresh(0))
        assertTrue(ScreenRules.isFresh(15_000))
        assertFalse(ScreenRules.isFresh(15_001))
    }

    @Test fun aReadingAnswersATapOnlyIfTakenAfterIt() {
        assertTrue(ScreenRules.answersTap(1_000, 1_000))
        assertTrue(ScreenRules.answersTap(2_000, 1_000))
        assertFalse(ScreenRules.answersTap(999, 1_000))
    }

    @Test fun aDraftGivesUpAfterTwentyFiveSeconds() {
        assertFalse(ScreenRules.waitExpired(1_000 + 25_000, 1_000))
        assertTrue(ScreenRules.waitExpired(1_000 + 25_001, 1_000))
    }

    @Test fun staleLimitIsTwelveMinutesAndFreshIsShorter() {
        assertEquals(12 * 60_000L, ScreenRules.MAX_AGE_MS)
        assertTrue(ScreenRules.FRESH_MS < ScreenRules.MAX_AGE_MS)
    }

    // ---- why there is no odometer ----

    private val cars = listOf("Prius v" to "prius-v", "Miata" to "mazda-nc", "Elantra" to "hyundai-elantra")
    private fun st(recording: Boolean = true, vehicle: String = "prius-v", simulated: Boolean = false) =
        LoggerStatus(recording, vehicle, simulated, vehicle)

    @Test fun theCarTheLoggerIsRecordingIsPickedByName() {
        assertEquals("Miata", ScreenRules.autoCar(st(vehicle = "mazda-nc"), cars))
        assertEquals("Prius v", ScreenRules.autoCar(st(), cars))
    }

    @Test fun noCarIsPickedWhenTheLoggerIsSilentIdleSimulatedOrOnAnUnlistedCar() {
        assertNull(ScreenRules.autoCar(null, cars))
        assertNull(ScreenRules.autoCar(st(recording = false), cars))
        assertNull(ScreenRules.autoCar(st(simulated = true), cars))
        assertNull(ScreenRules.autoCar(st(vehicle = ""), cars))
    }

    @Test fun aCarWithNoChipIsOtherAndTakesTheLoggersName() {
        assertEquals("Other", ScreenRules.autoCar(st(vehicle = "generic-obd2"), cars))
        assertEquals("Other", ScreenRules.autoCar(st(vehicle = "mazda-3"), cars))
        assertEquals("2011 Mazda 3", ScreenRules.shiftCar("Other", " 2011 Mazda 3 "))
        assertEquals("Other", ScreenRules.shiftCar("Other", ""))
        assertEquals("Miata", ScreenRules.shiftCar("Miata", "2011 Mazda 3"))
    }

    @Test fun aShiftsCarFindsItsChip() {
        assertEquals("Miata", ScreenRules.chipFor("Miata", cars))
        assertEquals("Other", ScreenRules.chipFor("2011 Mazda 3", cars))
        assertNull(ScreenRules.chipFor("", cars))
    }

    @Test fun otherUsesTheCarTheLoggerIsRecordingForItsEstimate() {
        val withOther = cars + ("Other" to "")
        assertEquals("subaru-x", ScreenRules.loggerIdFor("Other", st(vehicle = "subaru-x"), withOther))
        assertNull(ScreenRules.loggerIdFor("Other", st(recording = false), withOther))
        assertNull(ScreenRules.loggerIdFor("Other", st(simulated = true), withOther))
        assertNull(ScreenRules.loggerIdFor("Other", null, withOther))
        assertEquals("mazda-nc", ScreenRules.loggerIdFor("Miata", st(vehicle = "x"), withOther))
    }

    @Test fun otherHasNoOdometerSourceAndANamelessLoggerIdIsNotMatched() {
        val withOther = cars + ("Other" to "")
        assertTrue(ScreenRules.whyNoOdo(st(vehicle = "mazda-3"), "Other", withOther)!!.contains("No odometer source"))
        assertEquals("Other", ScreenRules.autoCar(st(vehicle = "x"), withOther))
    }

    @Test fun noAnswerMeansTheLoggerMayNotBeInstalled() {
        assertTrue(ScreenRules.whyNoOdo(null, "Prius v", cars)!!.contains("is it installed"))
    }

    @Test fun aLoggerNotRecordingSaysSoAndNamesTheCar() {
        val why = ScreenRules.whyNoOdo(st(recording = false), "Prius v", cars)!!
        assertTrue(why, why.contains("not recording") && why.contains("Prius v"))
    }

    @Test fun aSimulatedCarIsNotARealOdometer() {
        assertTrue(ScreenRules.whyNoOdo(st(simulated = true), "Prius v", cars)!!.contains("simulated"))
    }

    @Test fun anotherCarIsNamedByItsShortName() {
        val why = ScreenRules.whyNoOdo(st(vehicle = "hyundai-elantra"), "Prius v", cars)!!
        assertTrue(why, why.contains("recording Elantra, not Prius v"))
    }

    @Test fun anUnknownLoggerCarIsShownByItsId() {
        val why = ScreenRules.whyNoOdo(st(vehicle = "mystery"), "Prius v", cars)!!
        assertTrue(why, why.contains("recording mystery, not Prius v"))
    }

    @Test fun theMiataAndElantraHaveNoOdometerSourceEvenWhenRecorded() {
        assertTrue(ScreenRules.whyNoOdo(st(vehicle = "mazda-nc"), "Miata", cars)!!.contains("no odometer source"))
        assertTrue(ScreenRules.whyNoOdo(st(vehicle = "hyundai-elantra"), "Elantra", cars)!!.contains("no odometer source"))
    }

    @Test fun thePriusRecordedByTheLoggerHasNoReason() {
        assertNull(ScreenRules.whyNoOdo(st(vehicle = "prius-v"), "Prius v", cars))
    }

    @Test fun aCarNotInTheListIsNotBlamedOnTheLogger() {
        // want is null: the screen cannot compare, so it falls through to the Miata/Elantra rule (neither) and gives no reason.
        assertNull(ScreenRules.whyNoOdo(st(vehicle = "prius-v"), "Truck", cars))
    }

    @Test fun theMessageUnderTheBoxFollowsTheReason() {
        assertEquals("No odometer from the logger: type one, or save without", ScreenRules.noOdoMessage(null))
        assertEquals("The logger is on its simulated car: type the odometer: type one, or save without",
            ScreenRules.noOdoMessage("The logger is on its simulated car: type the odometer"))
        val miata = ScreenRules.noOdoMessage("The Miata has no odometer source yet: type it")
        assertTrue(miata, miata.endsWith(". Type it once: the logger then guesses from it"))
    }

    // ---- the estimate line ----

    @Test fun anEstimateSaysWhereItCameFrom() {
        val clock = { _: Long -> "14:05" }
        val read = ScreenRules.estimateText(Estimate(88_012.6, "read", 1L, 12.6, false, "prius-v"), clock)
        assertEquals("ESTIMATED 88013: read from the car 88000 at 14:05, plus 12.6 mi driven since (from recorded speed). Change it to the real reading if you can.", read)
        val typed = ScreenRules.estimateText(Estimate(50_100.0, "typed", 1L, 0.0, true, "mazda-nc"), clock)
        assertTrue(typed, typed.startsWith("ESTIMATED 50100: typed 50100 at 14:05, plus 0.0 mi"))
    }

    @Test fun carrierInitialComesBeforeTheAction() {
        assertEquals("WS P", ScreenRules.withCarrier("WS", "P"))
        assertEquals("G", ScreenRules.withCarrier("", "G"))
    }

    @Test fun warnsOnlyWhenMoreThanOneShiftIsOpen() {
        assertEquals("", ScreenRules.openShiftsWarning(1))
        assertEquals(true, ScreenRules.openShiftsWarning(2).contains("2 shifts are open"))
    }
}
