// LookSoon.kt: makes a searching recorder look for the adapter now instead of waiting out its back-off, when something
// says the person is probably at the car: the adapter appeared, the phone joined a classic Bluetooth device (the car's
// hands-free), started charging, lost a Wi-Fi network (left a Wi-Fi area), or the app was opened. The recorder's own
// wake acts only while it is searching (it never drops a live link), and everything here is rate limited, so a
// flapping Wi-Fi or a charger cable cannot make it search all the time. The last cause is kept to show on screen.
// The triggers are registered by RecorderService while it runs: the back-off only exists while it does. Not run on a phone yet.
package obdx.logger

import android.bluetooth.BluetoothDevice
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import org.json.JSONObject
import kotlin.concurrent.thread

object LookSoon {
    private const val MIN_GAP_MS = 60_000L // between two automatic prompts (the Look now button and the adapter appearing ignore it)
    private var lastTry = 0L
    @Volatile var lastWhy = "" // what last made the recorder look at once
    @Volatile var lastAt = 0L

    fun now(why: String, force: Boolean = false) {
        val e = AppState.engine ?: return
        val t = System.currentTimeMillis()
        synchronized(this) {
            if (!force && t - lastTry < MIN_GAP_MS) return
            lastTry = t
        }
        thread(name = "obdx-looksoon") {
            try {
                if (JSONObject(e.statusJSON()).getString("state") != "searching") return@thread // listening or recording: nothing to hurry
                lastWhy = why; lastAt = t
                AppState.add("looking now: $why")
                e.wake()
            } catch (x: Exception) { AppState.add("look now ($why): $x") }
        }
    }
}

/** The system events that call LookSoon, registered while the recorder service runs. */
class LookTriggers(private val ctx: Context) {
    private val cm = ctx.getSystemService(ConnectivityManager::class.java)
    private var registered = false

    private val receiver = object : BroadcastReceiver() {
        override fun onReceive(c: Context, i: Intent) {
            when (i.action) {
                Intent.ACTION_POWER_CONNECTED -> LookSoon.now("the phone started charging")
                BluetoothDevice.ACTION_ACL_CONNECTED -> {
                    @Suppress("DEPRECATION") val d = i.getParcelableExtra<BluetoothDevice>(BluetoothDevice.EXTRA_DEVICE) ?: return
                    // Our own link to the adapter (and any other low-energy gadget) is not "the car": only classic Bluetooth counts.
                    if (d.type == BluetoothDevice.DEVICE_TYPE_LE || d.address.equals(AutoStart.address(c), ignoreCase = true)) return
                    val name = try { d.name } catch (x: SecurityException) { null }
                    LookSoon.now("Bluetooth connected to ${name ?: d.address}")
                }
            }
        }
    }

    private val wifi = object : ConnectivityManager.NetworkCallback() {
        override fun onLost(network: Network) { LookSoon.now("left a Wi-Fi network") }
    }

    fun register() {
        if (registered) return
        registered = true
        val f = IntentFilter().apply { addAction(Intent.ACTION_POWER_CONNECTED); addAction(BluetoothDevice.ACTION_ACL_CONNECTED) }
        ctx.registerReceiver(receiver, f, Context.RECEIVER_NOT_EXPORTED) // system broadcasts only: the system still delivers them, and other apps cannot send these actions to us
        try {
            cm.registerNetworkCallback(NetworkRequest.Builder().addTransportType(NetworkCapabilities.TRANSPORT_WIFI).build(), wifi)
        } catch (x: Exception) { AppState.add("not watching Wi-Fi: $x") }
    }

    fun unregister() {
        if (!registered) return
        registered = false
        try { ctx.unregisterReceiver(receiver) } catch (x: Exception) { }
        try { cm.unregisterNetworkCallback(wifi) } catch (x: Exception) { }
    }
}
