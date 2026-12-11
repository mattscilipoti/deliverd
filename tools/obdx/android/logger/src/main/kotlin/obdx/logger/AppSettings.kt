// AppSettings.kt: every saved choice and remembered fact of the app, in one preference file ("settings"), read and written by name here and
// nowhere else. It replaces four files ("obdx", "autostart", "MainActivity", "lastcar"): the first time it is opened it copies what they
// held (AppSettingsMigration.plan). The old files are left where they are, unused: a few bytes, and a way back if this build is replaced by an
// older one. One adapter address: the one the person chose for auto start, else the one the last scan found.
package obdx.logger

import android.content.Context
import android.content.SharedPreferences
import obdx.logger.AppSettingsMigration.K

class AppSettings private constructor(private val p: SharedPreferences) {
    /** The adapter this phone uses. Set by choosing it for auto start, or by a scan that found one when none was chosen. */
    // Always upper case: Android's own calls (BluetoothAdapter.getRemoteDevice, scan results) use upper case, the companion-device picker gives
    // lower case, and the two must compare equal. Read back upper-cased too, so a value saved in lower case by an earlier build still works.
    var adapter: String? get() = p.getString(K.ADAPTER, null)?.uppercase(); set(v) { p.edit().putString(K.ADAPTER, v?.uppercase()).apply() }
    /** Auto start is on: the adapter was chosen in Android's picker and Android watches for it. */
    val autoStart: Boolean get() = p.getBoolean(K.AUTO_START, false)
    val armedMs: Long get() = p.getLong(K.ARMED_MS, 0)

    /** The person chose [mac] in the picker: it is the adapter, and auto start is on. */
    fun arm(mac: String) { p.edit().putString(K.ADAPTER, mac.uppercase()).putBoolean(K.AUTO_START, true).putLong(K.ARMED_MS, System.currentTimeMillis()).remove(K.EVENT).apply() }
    /** Auto start is off. The adapter address stays: the recorder still connects to it directly. */
    fun disarm() { p.edit().putBoolean(K.AUTO_START, false).remove(K.ARMED_MS).remove(K.EVENT).apply() }

    /** The last thing Android told us about the adapter: ("appeared" or "disappeared", epoch ms), or null. */
    fun lastEvent(): Pair<String, Long>? = p.getString(K.EVENT, null)?.let { it to p.getLong(K.EVENT_MS, 0) }
    val event: String? get() = p.getString(K.EVENT, null)
    fun appeared(now: Long) { p.edit().putString(K.EVENT, "appeared").putLong(K.EVENT_MS, now).apply() }
    fun disappeared(now: Long) { p.edit().putString(K.EVENT, "disappeared").putLong(K.EVENT_MS, now).putLong(K.GONE_MS, now).apply() }

    /** The hold-off after a Stop (AdapterRules.Hold). */
    fun hold(): AdapterRules.Hold = AdapterRules.Hold(p.getLong(K.HELD_MS, 0), p.getBoolean(K.HELD_IN_RANGE, false), p.getLong(K.GONE_MS, 0))
    fun setHold(now: Long) { p.edit().putLong(K.HELD_MS, now).putBoolean(K.HELD_IN_RANGE, true).apply() }
    fun clearHold() { p.edit().remove(K.HELD_MS).remove(K.HELD_IN_RANGE).apply() }

    var startedByAdapter: Boolean get() = p.getBoolean(K.STARTED_BY_ADAPTER, false); set(v) { p.edit().putBoolean(K.STARTED_BY_ADAPTER, v).apply() }

    var simulate: Boolean get() = p.getBoolean(K.SIMULATE, false); set(v) { p.edit().putBoolean(K.SIMULATE, v).apply() }
    /** The vehicle chosen on the main screen: "auto" or a garage id ("" when never chosen). */
    var vehicle: String get() = p.getString(K.VEHICLE, "") ?: ""; set(v) { p.edit().putString(K.VEHICLE, v).apply() }

    /** The last real run: its database folder and OBD_dialect id (the odometer estimate and the Databases screen need them when nothing runs). */
    val lastFolder: String get() = p.getString(K.LAST_FOLDER, "") ?: ""
    val lastDialect: String get() = p.getString(K.LAST_DIALECT, "") ?: ""
    fun setLastFolder(folder: String) { p.edit().putString(K.LAST_FOLDER, folder).apply() }
    fun setLastRun(folder: String, dialect: String) { p.edit().putString(K.LAST_FOLDER, folder).putString(K.LAST_DIALECT, dialect).apply() }

    companion object {
        private const val FILE = "settings"
        @Volatile private var instance: AppSettings? = null

        /** The app's settings. The first call in a process copies the four old files in, once (it is a no-op after, here and in later processes). */
        fun of(ctx: Context): AppSettings = instance ?: synchronized(this) {
            instance ?: run {
                val app = ctx.applicationContext
                val s = AppSettings(app.getSharedPreferences(FILE, Context.MODE_PRIVATE))
                if (!s.p.getBoolean(K.MIGRATED, false)) s.migrate(app)
                instance = s
                s
            }
        }
    }

    private fun migrate(app: Context) {
        fun all(name: String): Map<String, Any?> = app.getSharedPreferences(name, Context.MODE_PRIVATE).all
        val r = AppSettingsMigration.plan(AppSettingsMigration.Old(all("obdx"), all("autostart"), all("MainActivity"), all("lastcar")))
        val e = p.edit()
        for ((k, v) in r.values) when (v) {
            is String -> e.putString(k, v); is Long -> e.putLong(k, v); is Boolean -> e.putBoolean(k, v)
            is Int -> e.putLong(k, v.toLong())
        }
        e.apply()
        r.notes.forEach { AutoLog.add(app, it) }
    }
}
