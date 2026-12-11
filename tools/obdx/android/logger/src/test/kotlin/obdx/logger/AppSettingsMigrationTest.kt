package obdx.logger

import obdx.logger.AppSettingsMigration.K
import obdx.logger.AppSettingsMigration.Old
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

// The four old preference files become one: what moves, what wins, what is left out.
class AppSettingsMigrationTest {
    private val mac = "AA:BB:CC:DD:EE:01"

    @Test fun aFreshInstallStartsEmptyAndIsMarkedDone() {
        val r = AppSettingsMigration.plan(Old())
        assertEquals(mapOf<String, Any>(K.MIGRATED to true), r.values)
    }

    // What the phone held on 2026-12-11: auto start on, a run's state, the screen's choices, the last real run.
    @Test fun aTypicalPhoneMovesEverything() {
        val r = AppSettingsMigration.plan(Old(
            obdx = mapOf("last" to mac),
            autostart = mapOf("address" to mac, "armed_ms" to 100L, "event" to "disappeared", "event_ms" to 200L, "gone_ms" to 200L,
                "held_ms" to 150L, "held_in_range" to true, "auto_started" to false),
            mainActivity = mapOf("simulate" to false, "vehicle" to "5NPDH4AE8EH545238", "last_folder" to "db-545238"),
            lastcar = mapOf("folder" to "db-545238", "vehicle" to "hyundai-elantra")))
        val v = r.values
        assertEquals(mac, v[K.ADAPTER]); assertEquals(true, v[K.AUTO_START])
        assertEquals(100L, v[K.ARMED_MS]); assertEquals("disappeared", v[K.EVENT]); assertEquals(200L, v[K.EVENT_MS]); assertEquals(200L, v[K.GONE_MS])
        assertEquals(150L, v[K.HELD_MS]); assertEquals(true, v[K.HELD_IN_RANGE]); assertEquals(false, v[K.STARTED_BY_ADAPTER])
        assertEquals(false, v[K.SIMULATE]); assertEquals("5NPDH4AE8EH545238", v[K.VEHICLE])
        assertEquals("db-545238", v[K.LAST_FOLDER]); assertEquals("hyundai-elantra", v[K.LAST_DIALECT])
        assertEquals(true, v[K.MIGRATED])
        assertTrue("no difference between addresses to report", r.notes.none { "differ" in it })
    }

    // Both "lastcar" and the screen's file had a key called "vehicle", with different meanings: the screen's choice must stay the choice.
    @Test fun theVehicleChoiceAndTheLastDialectDoNotMix() {
        val r = AppSettingsMigration.plan(Old(mainActivity = mapOf("vehicle" to "auto"), lastcar = mapOf("vehicle" to "mazda-nc", "folder" to "db-221379")))
        assertEquals("auto", r.values[K.VEHICLE]); assertEquals("mazda-nc", r.values[K.LAST_DIALECT])
    }

    @Test fun theAutoStartAdapterWinsOverTheScannedOneAndSaysSo() {
        val r = AppSettingsMigration.plan(Old(obdx = mapOf("last" to "11:11"), autostart = mapOf("address" to "22:22")))
        assertEquals("22:22", r.values[K.ADAPTER]); assertEquals(true, r.values[K.AUTO_START])
        assertTrue(r.notes.any { "differ" in it && "22:22" in it && "11:11" in it })
    }

    // Found on the phone 2026-12-11: the picker gave "66:1e:87:05:04:78" and the scan "66:1E:87:05:04:78". Same adapter: upper case, no "differ" note.
    @Test fun theSameAddressInTwoCasesIsOneAddressInUpperCase() {
        val r = AppSettingsMigration.plan(Old(obdx = mapOf("last" to "66:1E:87:05:04:78"), autostart = mapOf("address" to "66:1e:87:05:04:78")))
        assertEquals("66:1E:87:05:04:78", r.values[K.ADAPTER])
        assertTrue(r.notes.none { "differ" in it })
    }

    @Test fun aScannedAdapterAloneIsTheAdapterButAutoStartStaysOff() {
        val r = AppSettingsMigration.plan(Old(obdx = mapOf("last" to "11:11")))
        assertEquals("11:11", r.values[K.ADAPTER]); assertNull(r.values[K.AUTO_START])
    }

    @Test fun autoStartTurnedOffBeforeLeavesNoAutoStart() {
        // disable() used to remove "address": an old file with no address means auto start was off.
        val r = AppSettingsMigration.plan(Old(obdx = mapOf("last" to "11:11"), autostart = mapOf("auto_started" to false)))
        assertNull(r.values[K.AUTO_START]); assertEquals(false, r.values[K.STARTED_BY_ADAPTER])
    }

    @Test fun theServicesRecordOfTheLastRunBeatsTheScreensCopy() {
        assertEquals("db-new", AppSettingsMigration.plan(Old(mainActivity = mapOf("last_folder" to "db-old"), lastcar = mapOf("folder" to "db-new"))).values[K.LAST_FOLDER])
        assertEquals("db-old", AppSettingsMigration.plan(Old(mainActivity = mapOf("last_folder" to "db-old"))).values[K.LAST_FOLDER])
    }

    @Test fun blankAndWrongTypedValuesAreLeftOut() {
        val r = AppSettingsMigration.plan(Old(autostart = mapOf("address" to "", "event" to 5L, "held_ms" to "soon"), mainActivity = mapOf("vehicle" to "", "simulate" to "yes")))
        assertEquals(mapOf<String, Any>(K.MIGRATED to true), r.values)
    }

    @Test fun everyKeyIsDistinct() {
        val keys = K::class.java.declaredFields.filter { it.type == String::class.java }.map { it.get(null) as String }
        assertEquals(keys.size, keys.toSet().size)
        assertFalse(keys.isEmpty())
    }
}
