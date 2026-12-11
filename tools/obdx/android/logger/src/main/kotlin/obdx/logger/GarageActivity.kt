// GarageActivity.kt: the cars this phone has met, by VIN (mobile.Garage, garage.json in the app's files folder).
// One card per car: the person's nickname (tap Rename), the profile it runs on, the VIN, model year, when it was
// first and last seen, and how much recording it holds. The car being recorded now is marked. Read-mostly: the
// edits are the nickname and "Look up model" (the make, model and year from NHTSA's decoder, asked with the VIN's model part only:
// the individual part of the VIN, check digit, plant and serial, is replaced by "*" before anything is sent; the person sees the
// exact text and must confirm). Nothing here deletes data.
package obdx.logger

import android.app.Activity
import android.app.AlertDialog
import android.graphics.Color
import android.os.Bundle
import android.text.InputType
import android.view.ViewGroup
import android.view.WindowInsets
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import org.json.JSONArray
import org.json.JSONObject
import java.io.File

class GarageActivity : Activity() {
    private fun dp(n: Int) = (n * resources.displayMetrics.density).toInt() // sizes in dp, so they scale with the screen
    private lateinit var col: LinearLayout

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(dp(16), dp(16), dp(16), dp(16)) }
        col.setOnApplyWindowInsetsListener { v, insets ->
            val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
            v.setPadding(dp(16) + bars.left, dp(16) + bars.top, dp(16) + bars.right, dp(16) + bars.bottom)
            WindowInsets.CONSUMED
        }
        setContentView(ScrollView(this).apply { addView(col) })
    }

    override fun onResume() { super.onResume(); render() }

    private fun size(dir: File): Long = dir.walkTopDown().filter { it.isFile }.sumOf { it.length() }
    private fun fmtSize(n: Long) = if (n < 1_000_000) "%d KB".format(n / 1000) else "%.1f MB".format(n / 1e6)
    private fun day(iso: String) = iso.take(16).replace('T', ' ')

    private fun render() {
        try { mobile.Mobile.rematch(filesDir.path) } catch (e: Exception) { AppState.add("re-match: $e") } // the list is right without a connection
        col.removeAllViews()
        col.addView(Button(this).apply { minHeight = dp(48); text = "← Back"; contentDescription = "Back"; isAllCaps = false; setOnClickListener { finish() } })
        col.addView(TextView(this).apply { text = "Vehicles"; textSize = 20f })
        val cars = try { JSONArray(mobile.Mobile.garage(filesDir.path)) } catch (e: Exception) { JSONArray() }
        if (cars.length() == 0) {
            col.addView(TextView(this).apply { textSize = 15f; setPadding(dp(0), dp(24), dp(0), dp(0))
                text = "No vehicle yet. Choose \"Auto\" and start the recorder with the vehicle on: its VIN is read and it is added here. A vehicle that does not give its VIN is added by hand from the main screen's Vehicle list." })
            return
        }
        // Most recently seen first.
        val list = (0 until cars.length()).map { cars.getJSONObject(it) }.sortedByDescending { it.getString("last_seen") }
        for (c in list) col.addView(card(c))
    }

    private fun card(c: JSONObject): LinearLayout {
        val folder = c.getString("folder")
        val now = AppState.engine != null && !AppState.simulated && AppState.folder == folder
        val nick = c.optString("nickname")
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(dp(20), dp(16), dp(20), dp(16))
            setBackgroundColor(if (now) Color.parseColor("#E8F5E9") else Color.parseColor("#F2F2F2")) }
        box.layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = dp(20) }
        // The cards are light, so their text is dark (the theme's own text colour is for the dark window).
        val ink = Color.parseColor("#1B1B1B")
        box.addView(TextView(this).apply { textSize = 18f; setTextColor(ink); text = (if (nick.isNotEmpty()) nick else c.getString("name")) + if (now) "   ● recording now" else "" })
        if (nick.isNotEmpty()) box.addView(TextView(this).apply { textSize = 14f; setTextColor(ink); text = c.getString("name") })
        val d = c.optJSONObject("decoded")
        if (d != null) box.addView(TextView(this).apply { textSize = 14f; setTextColor(ink)
            text = "model (NHTSA): " + listOf("${d.optInt("year")} ${d.optString("make")} ${d.optString("model")}", d.optString("trim"), d.optString("engine"), d.optString("body")).filter { it.isNotBlank() }.joinToString(" · ") })
        val dir = File(filesDir, folder)
        val data = if (dir.isDirectory) fmtSize(size(dir)) else "no data yet"
        box.addView(TextView(this).apply { textSize = 13f; setTextColor(ink); typeface = android.graphics.Typeface.MONOSPACE
            text = (if (c.optBoolean("manual")) "ADDED BY HAND, no VIN: you press Start and Stop yourself;\nnothing starts or stops it by itself\n" else "VIN ${c.getString("vin")}${if (c.optBoolean("check_ok")) "" else "  (check digit does not match)"}\n") +
                "year ${c.optInt("year")}  OBD_dialect ${c.optString("dialect").ifEmpty { "none matched (generic used)" }}\n" +
                "first seen ${day(c.getString("first_seen"))} UTC\nlast seen  ${day(c.getString("last_seen"))} UTC\n" +
                "folder $folder: $data" })
        val row = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
        row.addView(Button(this).apply { minHeight = dp(48); text = "Rename"; isAllCaps = false; setOnClickListener { rename(c.getString("id"), nick) } })
        if (d == null && !c.optBoolean("manual")) row.addView(Button(this).apply { minHeight = dp(48); text = "Look up model"; isAllCaps = false; setOnClickListener { lookUp(c.getString("vin")) } })
        box.addView(row)
        return box
    }

    // Asks NHTSA's vPIC decoder (free, no account) for the car's make, model and year. Only the model part of the VIN goes in the
    // request (mobile.Mobile.lookupURL replaces the check digit, plant and serial with "*"), and the person sees it first.
    private fun lookUp(vin: String) {
        val url = try { mobile.Mobile.lookupURL(vin) } catch (e: Exception) { AppState.add("model lookup: ${e.message}"); return }
        AlertDialog.Builder(this).setTitle("Look up the model?")
            .setMessage("This sends the model part of the VIN to the US government's vehicle decoder (vpic.nhtsa.dot.gov), and nothing else:\n\n" +
                url.substringAfter("DecodeVinValues/").substringBefore("?") + "\n\nThe * stand for the check digit, plant and serial number, which tell one car from another. It needs a network connection.")
            .setPositiveButton("Send") { _, _ ->
                Toast.makeText(this, "Looking up…", Toast.LENGTH_SHORT).show()
                Thread {
                    val result = try {
                        val c = java.net.URL(url).openConnection() as java.net.HttpURLConnection
                        c.connectTimeout = 10_000; c.readTimeout = 10_000
                        if (c.responseCode != 200) throw java.io.IOException("the decoder answered ${c.responseCode}")
                        val body = c.inputStream.bufferedReader().use { it.readText() }
                        mobile.Mobile.saveDecoded(filesDir.path, vin, body)
                        "ok"
                    } catch (e: Exception) { e.message ?: e.toString() }
                    runOnUiThread {
                        if (result == "ok") AppState.add("model looked up for …${vin.takeLast(6)}") else {
                            AppState.add("model lookup failed: $result")
                            Toast.makeText(this, "Lookup failed: $result", Toast.LENGTH_LONG).show()
                        }
                        render()
                    }
                }.start()
            }
            .setNegativeButton("Cancel", null).show()
    }

    private fun rename(id: String, current: String) {
        val input = EditText(this).apply { inputType = InputType.TYPE_CLASS_TEXT; setText(current); hint = "for example: my Prius" }
        AlertDialog.Builder(this).setTitle("Name for this vehicle").setView(input)
            .setPositiveButton("Save") { _, _ ->
                try { mobile.Mobile.setNickname(filesDir.path, id, input.text.toString()) } catch (e: Exception) { AppState.add("nickname not saved: ${e.message}") }
                render()
            }
            .setNegativeButton("Cancel", null).show()
    }
}
