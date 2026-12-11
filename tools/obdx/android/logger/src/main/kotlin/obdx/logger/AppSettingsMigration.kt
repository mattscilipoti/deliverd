// AppSettingsMigration.kt: the plain-Kotlin part of AppSettings (no Android), so it can be tested on the laptop. Before 2026-12-11 the app kept
// its saved choices in four preference files ("obdx", "autostart", "MainActivity", "lastcar"), two of which held an adapter address and
// two a "last folder". AppSettings keeps everything in one file; this works out what the one file starts with from what the four held.
package obdx.logger

object AppSettingsMigration {
    /** Keys of the one settings file. */
    object K {
        const val ADAPTER = "adapter"            // the one adapter address this phone uses (String)
        const val AUTO_START = "auto_start"      // auto start is on: the person chose the adapter in Android's picker (Boolean)
        const val ARMED_MS = "armed_ms"          // when auto start was armed (Long)
        const val EVENT = "event"                // the last thing Android said about the adapter: "appeared" or "disappeared" (String)
        const val EVENT_MS = "event_ms"
        const val GONE_MS = "gone_ms"            // when the adapter last went away (Long)
        const val HELD_MS = "held_ms"            // the hold-off after a Stop: when it was set (Long)
        const val HELD_IN_RANGE = "held_in_range"
        const val STARTED_BY_ADAPTER = "auto_started" // the run in progress was started by the adapter appearing (Boolean)
        const val SIMULATE = "simulate"          // "Simulate car" is ticked (Boolean)
        const val VEHICLE = "vehicle"            // the vehicle chosen on the main screen: "auto" or a garage id (String)
        const val LAST_FOLDER = "last_folder"    // the database folder of the last real run (String)
        const val LAST_DIALECT = "last_dialect"  // the OBD_dialect id of the last real run (String)
        const val MIGRATED = "migrated"          // the four old files have been read (Boolean)
    }

    /** The old files, by name, each as the map its SharedPreferences gives (`all`). A missing file is an empty map. */
    data class Old(val obdx: Map<String, Any?> = emptyMap(), val autostart: Map<String, Any?> = emptyMap(),
                   val mainActivity: Map<String, Any?> = emptyMap(), val lastcar: Map<String, Any?> = emptyMap())

    /** What to write into the one file, and what to say about it (for autostart.log). */
    data class Result(val values: Map<String, Any>, val notes: List<String>)

    fun plan(old: Old): Result {
        val v = linkedMapOf<String, Any>()
        val notes = mutableListOf<String>()
        fun str(m: Map<String, Any?>, k: String) = (m[k] as? String)?.takeIf { it.isNotEmpty() }

        // The adapter: the one Android was told to watch (auto start) wins over the one the scan last found. They are normally the same.
        // (Upper case: the picker gave lower case, the scan upper case; they are the same address.)
        val assoc = str(old.autostart, "address")?.uppercase()
        val scanned = str(old.obdx, "last")?.uppercase()
        val adapter = assoc ?: scanned
        if (adapter != null) v[K.ADAPTER] = adapter
        if (assoc != null) v[K.AUTO_START] = true
        if (assoc != null && scanned != null && assoc != scanned) notes.add("settings: the auto start adapter ($assoc) and the last scanned adapter ($scanned) differ; the auto start one is kept")

        // Auto start's own state moves over unchanged.
        for (k in listOf(K.ARMED_MS, K.EVENT_MS, K.GONE_MS, K.HELD_MS)) (old.autostart[k] as? Long)?.let { v[k] = it }
        str(old.autostart, K.EVENT)?.let { v[K.EVENT] = it }
        (old.autostart[K.HELD_IN_RANGE] as? Boolean)?.let { v[K.HELD_IN_RANGE] = it }
        (old.autostart[K.STARTED_BY_ADAPTER] as? Boolean)?.let { v[K.STARTED_BY_ADAPTER] = it }

        // The screen's choices.
        (old.mainActivity[K.SIMULATE] as? Boolean)?.let { v[K.SIMULATE] = it }
        str(old.mainActivity, K.VEHICLE)?.let { v[K.VEHICLE] = it }

        // The last real run: the service's record of it (lastcar) is written when the run starts, the screen's copy when it next looks.
        val folder = str(old.lastcar, "folder") ?: str(old.mainActivity, "last_folder")
        if (folder != null) v[K.LAST_FOLDER] = folder
        str(old.lastcar, "vehicle")?.let { v[K.LAST_DIALECT] = it }

        v[K.MIGRATED] = true
        notes.add("settings: moved the saved choices from four preference files into one" + (adapter?.let { " (adapter $it)" } ?: ""))
        return Result(v, notes)
    }
}
