// Gps.kt: a position for each entry, best effort. A tap never waits for it: the entry is saved at once with the
// freshest fix Android already has (if under two minutes old), and a current fix, when it arrives, is added to an
// entry that still has none. No permission or no fix leaves the location blank.
package triplog.phone

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.location.Address
import android.location.Geocoder
import android.location.Location
import android.location.LocationManager
import java.util.Locale

object Gps {
    private const val FRESH_MS = 2 * 60_000L

    fun allowed(ctx: Context) =
        ctx.checkSelfPermission(Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED

    private fun providers(lm: LocationManager) =
        listOf(LocationManager.FUSED_PROVIDER, LocationManager.GPS_PROVIDER, LocationManager.NETWORK_PROVIDER)
            .filter { lm.isProviderEnabled(it) }

    @Suppress("MissingPermission")
    fun lastFix(ctx: Context): Location? {
        if (!allowed(ctx)) return null
        val lm = ctx.getSystemService(LocationManager::class.java)
        val now = System.currentTimeMillis()
        return providers(lm).mapNotNull { lm.getLastKnownLocation(it) }
            .filter { now - it.time <= FRESH_MS }
            .minByOrNull { it.accuracy }
    }

    /** Asks for a current fix and calls [done] on the main thread with it (never with null). */
    @Suppress("MissingPermission")
    fun current(ctx: Context, done: (Location) -> Unit) {
        if (!allowed(ctx)) return
        val lm = ctx.getSystemService(LocationManager::class.java)
        val p = providers(lm).firstOrNull() ?: return
        lm.getCurrentLocation(p, null, ctx.mainExecutor) { it?.let(done) }
    }

    /** A short street address for a fix ("12 Main St, Annapolis"), or null when there is none or no network.
     *  Informational only. [done] is called on the main thread: Geocoder delivers on a background thread. */
    fun address(ctx: Context, loc: Location, done: (String?) -> Unit) {
        val main = ctx.mainExecutor
        if (!Geocoder.isPresent()) { done(null); return }
        Geocoder(ctx, Locale.getDefault()).getFromLocation(loc.latitude, loc.longitude, 1, object : Geocoder.GeocodeListener {
            override fun onGeocode(list: MutableList<Address>) {
                val text = list.firstOrNull()?.let(::short)
                main.execute { done(text) }
            }
            override fun onError(msg: String?) = main.execute { done(null) }
        })
    }

    private fun short(a: Address): String {
        val street = listOfNotNull(a.subThoroughfare, a.thoroughfare).joinToString(" ")
        val parts = listOf(street, a.locality ?: "").filter { it.isNotEmpty() }
        return if (parts.isEmpty()) a.getAddressLine(0) ?: "" else parts.joinToString(", ")
    }
}
