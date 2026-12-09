// BleLink.kt: one open Bluetooth LE connection to the ELM327 adapter (Veepeak OBDCheck BLE+), the
// phone side of mobile.Link. A port of tools/obdx/elmble/elmble.go: find the fff1 (notify) and fff2
// (write) characteristics of one service, write "cmd\r", collect notifications until the ELM's ">"
// prompt. A lost link is reported by throwing, so the Go recorder searches again.
package obdx.logger

import android.annotation.SuppressLint
import android.bluetooth.BluetoothDevice
import android.bluetooth.BluetoothGatt
import android.bluetooth.BluetoothGattCallback
import android.bluetooth.BluetoothGattCharacteristic
import android.bluetooth.BluetoothGattDescriptor
import android.bluetooth.BluetoothProfile
import android.content.Context
import java.io.IOException
import java.util.UUID
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Semaphore
import java.util.concurrent.TimeUnit

@SuppressLint("MissingPermission") // the app asks for BLUETOOTH_CONNECT before it starts the service
class BleLink(private val ctx: Context) : mobile.Link {
    private var gatt: BluetoothGatt? = null
    private var write: BluetoothGattCharacteristic? = null
    private var writeType = BluetoothGattCharacteristic.WRITE_TYPE_DEFAULT

    private val buf = StringBuilder() // notifications since the last request; guarded by itself
    private val prompt = Semaphore(0)
    private val writeDone = Semaphore(0)
    private val connected = CountDownLatch(1)
    private val discovered = CountDownLatch(1)
    private val subscribed = CountDownLatch(1)
    @Volatile private var dead = false
    private var timeouts = 0 // consecutive requests with no prompt
    private val req = Any() // one request at a time

    private val callback = object : BluetoothGattCallback() {
        override fun onConnectionStateChange(g: BluetoothGatt, status: Int, newState: Int) {
            if (newState == BluetoothProfile.STATE_CONNECTED && status == BluetoothGatt.GATT_SUCCESS) {
                connected.countDown()
            } else if (newState == BluetoothProfile.STATE_DISCONNECTED || status != BluetoothGatt.GATT_SUCCESS) {
                dead = true // wake everything that is waiting
                connected.countDown(); discovered.countDown(); subscribed.countDown()
                prompt.release(); writeDone.release()
            }
        }

        override fun onServicesDiscovered(g: BluetoothGatt, status: Int) {
            if (status != BluetoothGatt.GATT_SUCCESS) dead = true
            discovered.countDown()
        }

        override fun onDescriptorWrite(g: BluetoothGatt, d: BluetoothGattDescriptor, status: Int) {
            if (status != BluetoothGatt.GATT_SUCCESS) dead = true
            subscribed.countDown()
        }

        override fun onCharacteristicWrite(g: BluetoothGatt, c: BluetoothGattCharacteristic, status: Int) {
            writeDone.release()
        }

        override fun onCharacteristicChanged(g: BluetoothGatt, c: BluetoothGattCharacteristic, value: ByteArray) {
            val has: Boolean
            synchronized(buf) {
                buf.append(String(value, Charsets.ISO_8859_1))
                has = buf.indexOf(">") >= 0
            }
            if (has && prompt.availablePermits() == 0) prompt.release()
        }
    }

    /** Connects, finds the characteristics and subscribes. Throws when any step fails. */
    fun open(device: BluetoothDevice) {
        gatt = device.connectGatt(ctx, false, callback, BluetoothDevice.TRANSPORT_LE)
        if (!connected.await(10, TimeUnit.SECONDS) || dead) fail("connect timed out")
        if (!gatt!!.discoverServices()) fail("discoverServices did not start")
        if (!discovered.await(10, TimeUnit.SECONDS) || dead) fail("service discovery failed")

        // The adapter lists fff1 twice: in service fff0 (the ELM327 serial service) and again in a vendor
        // service. Use the notify and write characteristics of one service, the first that has both.
        var notify: BluetoothGattCharacteristic? = null
        for (s in gatt!!.services) {
            val n = s.characteristics.firstOrNull { it.uuid.toString().contains("fff1") }
            val w = s.characteristics.firstOrNull { it.uuid.toString().contains("fff2") }
            if (n != null && w != null) { notify = n; write = w; break }
        }
        if (notify == null || write == null) fail("fff1/fff2 characteristics not found in one service")
        writeType = if (write!!.properties and BluetoothGattCharacteristic.PROPERTY_WRITE != 0)
            BluetoothGattCharacteristic.WRITE_TYPE_DEFAULT else BluetoothGattCharacteristic.WRITE_TYPE_NO_RESPONSE

        if (!gatt!!.setCharacteristicNotification(notify, true)) fail("enable notifications failed")
        val cccd = notify!!.getDescriptor(CCCD) ?: fail("no notification descriptor")
        if (gatt!!.writeDescriptor(cccd, BluetoothGattDescriptor.ENABLE_NOTIFICATION_VALUE) != 0) fail("subscribe did not start")
        if (!subscribed.await(5, TimeUnit.SECONDS) || dead) fail("subscribe failed")
    }

    private fun fail(why: String): Nothing {
        close()
        throw IOException(why)
    }

    /** Lets go of the adapter so another app (or the laptop) can connect. */
    fun close() {
        dead = true
        gatt?.disconnect()
        gatt?.close()
        gatt = null
        prompt.release()
    }

    private fun reset() {
        synchronized(buf) { buf.setLength(0) }
        prompt.drainPermits()
    }

    private fun take(): String = synchronized(buf) {
        buf.toString().replace("\r", "\n").replace(">", "").trim()
    }

    private fun put(data: ByteArray) {
        val g = gatt ?: throw IOException("link is down")
        writeDone.drainPermits()
        val rc = g.writeCharacteristic(write!!, data, writeType)
        if (rc != 0) { dead = true; throw IOException("write failed (code $rc)") }
        if (writeType == BluetoothGattCharacteristic.WRITE_TYPE_DEFAULT && !writeDone.tryAcquire(2, TimeUnit.SECONDS)) {
            dead = true
            throw IOException("write not confirmed")
        }
    }

    // A request with no reply in time returns what arrived (often nothing) without an error, like any slow
    // answer; three in a row is a lost link. Same rule as elmble.Link.Send.
    override fun send(cmd: String, timeoutMs: Long): String = synchronized(req) {
        if (dead) throw IOException("link is down")
        reset()
        put((cmd + "\r").toByteArray(Charsets.ISO_8859_1))
        if (prompt.tryAcquire(timeoutMs, TimeUnit.MILLISECONDS) && !dead) {
            timeouts = 0
        } else if (dead) {
            throw IOException("link lost")
        } else {
            timeouts++
            if (timeouts >= 3) { dead = true; throw IOException("adapter not answering ($timeouts timeouts in a row)") }
        }
        take()
    }

    // Monitor-all (ATMA) for ms, then stop it and return the frames. A bare CR must not be sent after the
    // adapter ended monitoring itself (BUFFER FULL): it would repeat ATMA. Same as elmble.Link.Listen.
    override fun listen(ms: Long): String = synchronized(req) {
        if (dead) throw IOException("link is down")
        reset()
        put("ATMA\r".toByteArray(Charsets.ISO_8859_1))
        if (!prompt.tryAcquire(ms, TimeUnit.MILLISECONDS)) {
            put("\r".toByteArray(Charsets.ISO_8859_1))
            if (!prompt.tryAcquire(5, TimeUnit.SECONDS) && dead) throw IOException("adapter gone while listening")
        }
        if (dead) throw IOException("adapter gone while listening")
        Thread.sleep(100) // trailing frames and STOPPED
        take()
    }

    private companion object {
        val CCCD: UUID = UUID.fromString("00002902-0000-1000-8000-00805f9b34fb")
    }
}
