// AutoStart.kt: starts the recorder by itself when the OBD adapter comes into Bluetooth range (the phone is in the
// car) and stops it when the adapter goes away. Android's companion-device feature does the watching: once the
// person picks the adapter in the system dialog (associate), the system wakes AdapterPresenceService when the
// adapter appears or disappears, even with this app closed, and an app woken that way may start its foreground
// service. The car is the one chosen on the main screen (saved in its preferences). Nothing here connects to the
// adapter: the recorder does that, as when started by hand. Not run on a phone yet.
package obdx.logger

import android.companion.AssociationInfo
import android.companion.AssociationRequest
import android.companion.BluetoothLeDeviceFilter
import android.companion.CompanionDeviceManager
import android.companion.CompanionDeviceService
import android.content.Context
import android.content.Intent
import android.content.IntentSender
import android.app.Activity
import java.util.concurrent.Executor
import java.util.regex.Pattern

object AutoStart {
    private const val PREFS = "autostart"
    const val HOLD_MS = AdapterRules.HOLD_MS // how long the adapter must stay away after a Stop before its next appearance counts as a new trip (flaps seen: 1 to 10 s)

    fun address(ctx: Context): String? = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getString("address", null)

    /** Asks the person to pick the adapter (system dialog), then watches for it. done(null) on success, else the reason. */
    fun enable(act: Activity, done: (String?) -> Unit) {
        val cdm = act.getSystemService(CompanionDeviceManager::class.java)
        val name = Pattern.compile("(?i).*(obd|veepeak|vlink|elm|carista).*") // the same hints the scan uses (BleTransport)
        val req = AssociationRequest.Builder()
            .addDeviceFilter(BluetoothLeDeviceFilter.Builder().setNamePattern(name).build())
            .setSingleDevice(false).build()
        val onUi = Executor { act.runOnUiThread(it) }
        cdm.associate(req, onUi, object : CompanionDeviceManager.Callback() {
            override fun onAssociationPending(intentSender: IntentSender) {
                try { act.startIntentSenderForResult(intentSender, 7, null, 0, 0, 0) } catch (e: Exception) { done("could not show the picker: $e") }
            }
            override fun onAssociationCreated(info: AssociationInfo) {
                val mac = info.deviceMacAddress?.toString()
                if (mac == null) { done("the chosen device has no address"); return }
                act.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putString("address", mac).putLong("armed_ms", System.currentTimeMillis()).remove("event").apply()
                try {
                    @Suppress("DEPRECATION") cdm.startObservingDevicePresence(mac)
                    done(null)
                } catch (e: Exception) { done("could not watch the adapter: $e") }
            }
            override fun onFailure(error: CharSequence?) { done(error?.toString() ?: "no adapter chosen") }
        })
    }

    /** The last thing Android told us about the adapter: ("appeared" or "disappeared", epoch ms), or null if nothing since it was armed. */
    fun lastEvent(ctx: Context): Pair<String, Long>? {
        val p = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        val e = p.getString("event", null) ?: return null
        return e to p.getLong("event_ms", 0)
    }

    /** The person pressed Stop: ignore the adapter appearing until it has been away for HOLD_MS, 60 s (it can flap in and out of range) or Start is pressed. */
    // The hold only guards against the adapter flapping while it is in range, so it is set only then: when the adapter is already
    // out of range (the last thing Android said was "disappeared"), its next appearance is the car being started again and must start
    // the recorder. A hold from before (no "held_in_range" key) is dropped when the adapter next appears.
    fun holdOff(ctx: Context) {
        val p = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        if (!AdapterRules.holdAfterStop(p.getString("event", null))) {
            p.edit().remove("held_ms").remove("held_in_range").apply()
            AutoLog.add(ctx, "Stop pressed with the adapter out of range: no hold-off, the next time it appears the recorder starts")
            return
        }
        p.edit().putLong("held_ms", System.currentTimeMillis()).putBoolean("held_in_range", true).apply()
        AutoLog.add(ctx, "hold-off set: Stop pressed with the adapter in range; its appearing is ignored until it has been away 60 s or you press Start")
    }
    fun release(ctx: Context) {
        ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().remove("held_ms").remove("held_in_range").apply()
        AutoLog.add(ctx, "hold-off cleared")
    }

    /** The recorder was started by the adapter appearing, so the adapter going away stops it. Kept in preferences, not memory: a restarted
     *  process must still stop what the adapter started. Cleared by every stop and by a start by hand (a run you started is yours to stop). */
    fun startedByAdapter(ctx: Context): Boolean = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getBoolean("auto_started", false)
    fun setStartedByAdapter(ctx: Context, on: Boolean) { ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putBoolean("auto_started", on).apply() }

    fun armedAt(ctx: Context): Long = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getLong("armed_ms", 0)

    /** True when Android still has the association we saved the address for (it can drop it: the adapter was unpaired, app data cleared). */
    fun associated(ctx: Context): Boolean {
        val mac = address(ctx) ?: return false
        return try { ctx.getSystemService(CompanionDeviceManager::class.java).myAssociations.any { it.deviceMacAddress?.toString() == mac } }
        catch (e: Exception) { false }
    }

    fun disable(ctx: Context) {
        val cdm = ctx.getSystemService(CompanionDeviceManager::class.java)
        val mac = address(ctx) ?: return
        try { @Suppress("DEPRECATION") cdm.stopObservingDevicePresence(mac) } catch (e: Exception) { AppState.add("stop watching: $e") }
        cdm.myAssociations.filter { it.deviceMacAddress?.toString() == mac }.forEach {
            try { cdm.disassociate(it.id) } catch (e: Exception) { AppState.add("disassociate: $e") }
        }
        ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().remove("address").remove("armed_ms").remove("event").apply()
    }
}

/** Woken by the system when the watched adapter appears or goes away. */
class AdapterPresenceService : CompanionDeviceService() {
    // Only a run this service started is stopped by it: one started by hand stays until the person stops it.
    override fun onDeviceAppeared(associationInfo: AssociationInfo) {
        AppState.adapterInRange = true
        AutoLog.add(this, "adapter appeared (recorder running: ${AppState.engine != null}, starting: ${AppState.gate.starting})")
        getSharedPreferences("autostart", MODE_PRIVATE).edit().putString("event", "appeared").putLong("event_ms", System.currentTimeMillis()).apply()
        val own = getSharedPreferences("autostart", MODE_PRIVATE)
        val hold = AdapterRules.Hold(own.getLong("held_ms", 0), own.getBoolean("held_in_range", false), own.getLong("gone_ms", 0))
        when (val d = AdapterRules.onAppeared(AppState.engine != null, AppState.gate.starting, hold, System.currentTimeMillis())) {
            AdapterRules.Appeared.StartUnderWay -> { AutoLog.add(this, "adapter appeared again while a start is under way: nothing to do"); return } // a second event a second later
            AdapterRules.Appeared.AlreadyRunning -> { AppState.add("adapter in range; recorder already running"); LookSoon.now("the adapter appeared", force = true); return }
            is AdapterRules.Appeared.Held -> {
                AppState.add("adapter in range; not starting: you stopped the recorder by hand (press Start, or take the phone away for 60 s)")
                AutoLog.add(this, "not starting: held since you pressed Stop (away ${d.awayS} s of ${AutoStart.HOLD_MS / 1000} s needed)"); return
            }
            is AdapterRules.Appeared.Start -> {
                if (d.droppedOld) AutoLog.add(this, "dropped an old hold-off (set while the adapter was out of range, or by an older build)")
                if (d.clearHold) AutoStart.release(this)
            }
        }
        // Never the screen's choice: only a VIN can say which vehicle is there, so an adapter that appears always means Auto (an old
        // choice of one vehicle recorded any other vehicle under it).
        val vehicle = RecorderService.AUTO
        AppState.add("adapter in range: starting the recorder; the vehicle is identified by its VIN")
        AutoStart.setStartedByAdapter(this, true)
        AutoLog.add(this, "starting the recorder: Auto (the VIN says which vehicle)")
        try {
            startForegroundService(Intent(this, RecorderService::class.java).putExtra(RecorderService.EXTRA_VEHICLE, vehicle))
        } catch (e: Exception) {
            AutoStart.setStartedByAdapter(this, false)
            AppState.add("auto start refused: $e")
            AutoLog.add(this, "auto start refused by Android: $e")
        }
    }

    override fun onDeviceDisappeared(associationInfo: AssociationInfo) {
        AppState.adapterInRange = false
        // The flag is saved on disk, so it can outlive the run it described (the process was killed, e.g. by an install, and no stop ever cleared it).
        // With no recorder alive in this process (no engine, no start under way) it is stale: clear it, there is nothing to stop.
        val what = AdapterRules.onDisappeared(AutoStart.startedByAdapter(this), AppState.engine != null || AppState.gate.starting)
        if (what == AdapterRules.Disappeared.DropStaleFlag) { AutoStart.setStartedByAdapter(this, false); AutoLog.add(this, "dropped a stale 'started by auto start' flag (no recorder is running in this process)") }
        AutoLog.add(this, "adapter disappeared (started by auto start: ${AutoStart.startedByAdapter(this)})")
        getSharedPreferences("autostart", MODE_PRIVATE).edit().putString("event", "disappeared").putLong("event_ms", System.currentTimeMillis()).putLong("gone_ms", System.currentTimeMillis()).apply()
        if (what != AdapterRules.Disappeared.Stop) return
        AutoStart.setStartedByAdapter(this, false)
        AppState.add("adapter out of range: stopping the recorder")
        stopService(Intent(this, RecorderService::class.java))
    }
}
