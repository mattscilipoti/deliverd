// BleTransport.kt: finds the OBD adapter and opens a BleLink, the phone side of mobile.Transport. The
// Go recorder calls connect() on its back-off ladder. Like elmble.Connect: try the last address directly
// first (about two seconds), else scan 8 s for a device whose name looks like an OBD adapter (or, with auto start on, for the chosen adapter
// only), then
// connect with up to three tries. Only one link is kept open: the previous one is closed first, because
// Android allows few GATT clients and the adapter allows one connection.
package obdx.logger

import android.annotation.SuppressLint
import android.bluetooth.BluetoothAdapter
import android.bluetooth.BluetoothDevice
import android.bluetooth.BluetoothManager
import android.bluetooth.le.ScanCallback
import android.bluetooth.le.ScanResult
import android.content.Context
import java.io.IOException
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit

@SuppressLint("MissingPermission") // the app asks for BLUETOOTH_SCAN and BLUETOOTH_CONNECT before it starts the service
class BleTransport(private val ctx: Context, private val say: (String) -> Unit) : mobile.Transport {
    private val settings get() = AppSettings.of(ctx) // the one adapter address lives there
    private val bt: BluetoothAdapter = ctx.getSystemService(BluetoothManager::class.java).adapter
    private var current: BleLink? = null

    /** Closes the link if one is open (after a failed VIN read the adapter must not stay held). */
    @Synchronized
    fun close() { current?.close(); current = null }

    @Synchronized
    override fun connect(): mobile.Link {
        current?.close()
        current = null
        if (!bt.isEnabled) throw IOException("Bluetooth is off")

        settings.adapter?.let { addr ->
            try {
                val l = dial(bt.getRemoteDevice(addr))
                say("reconnected directly (no scan)")
                return l
            } catch (e: Exception) {
                say("direct reconnect failed (${e.message}); scanning")
            }
        }
        // With auto start on, the adapter is the one the person chose: another adapter in range (a neighbour's car) is never taken for it.
        val dev = scan(if (settings.autoStart) settings.adapter else null)
        var last: Exception? = null
        for (i in 1..3) {
            try {
                val l = dial(dev)
                if (!settings.autoStart) settings.adapter = dev.address // with auto start the chosen adapter stays the one
                say("connected to ${dev.address}")
                return l
            } catch (e: Exception) {
                last = e
                say("connect try $i failed: ${e.message}")
                Thread.sleep(3000)
            }
        }
        throw last ?: IOException("connect failed")
    }

    private fun dial(dev: BluetoothDevice): BleLink {
        val l = BleLink(ctx)
        l.open(dev)
        current = l
        return l
    }

    /** Scans 8 s. [only]: the one address to accept; null accepts any device whose name looks like an OBD adapter. */
    private fun scan(only: String?): BluetoothDevice {
        val scanner = bt.bluetoothLeScanner ?: throw IOException("no BLE scanner")
        val found = LinkedBlockingQueue<BluetoothDevice>()
        val seen = ConcurrentHashMap.newKeySet<String>()
        val cb = object : ScanCallback() {
            override fun onScanResult(callbackType: Int, r: ScanResult) {
                seen.add(r.device.address)
                val name = (r.scanRecord?.deviceName ?: r.device.name ?: "").lowercase()
                if (if (only != null) r.device.address.equals(only, ignoreCase = true) else HINTS.any { name.contains(it) }) found.offer(r.device)
            }
        }
        scanner.startScan(cb)
        val dev = try { found.poll(8, TimeUnit.SECONDS) } finally { scanner.stopScan(cb) }
        return dev ?: throw IOException(if (only != null) "the chosen adapter $only is not in range (${seen.size} BLE devices seen)" else "no OBD adapter in range (${seen.size} BLE devices seen)")
    }

    private companion object {
        val HINTS = listOf("obd", "veepeak", "vlink", "elm", "carista")
    }
}
