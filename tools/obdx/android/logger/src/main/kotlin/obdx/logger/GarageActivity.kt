// GarageActivity.kt: the cars this phone has met, by VIN (mobile.Garage, garage.json in the app's files folder).
// One card per car: the person's nickname (tap Rename), the profile it runs on, the VIN, model year, when it was
// first and last seen, and how much recording it holds. The car being recorded now is marked. Read-mostly: the
// only edit is the nickname. Nothing here deletes data.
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
import org.json.JSONArray
import org.json.JSONObject
import java.io.File

class GarageActivity : Activity() {
    private lateinit var col: LinearLayout

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(24, 24, 24, 24) }
        col.setOnApplyWindowInsetsListener { v, insets ->
            val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
            v.setPadding(24 + bars.left, 24 + bars.top, 24 + bars.right, 24 + bars.bottom)
            WindowInsets.CONSUMED
        }
        setContentView(ScrollView(this).apply { addView(col) })
    }

    override fun onResume() { super.onResume(); render() }

    private fun size(dir: File): Long = dir.walkTopDown().filter { it.isFile }.sumOf { it.length() }
    private fun fmtSize(n: Long) = if (n < 1_000_000) "%d KB".format(n / 1000) else "%.1f MB".format(n / 1e6)
    private fun day(iso: String) = iso.take(16).replace('T', ' ')

    private fun render() {
        col.removeAllViews()
        col.addView(Button(this).apply { text = "← Back"; isAllCaps = false; setOnClickListener { finish() } })
        col.addView(TextView(this).apply { text = "Cars (by VIN)"; textSize = 20f })
        val cars = try { JSONArray(mobile.Mobile.garage(filesDir.path)) } catch (e: Exception) { JSONArray() }
        if (cars.length() == 0) {
            col.addView(TextView(this).apply { textSize = 15f; setPadding(0, 24, 0, 0)
                text = "No car yet. Choose \"Auto\" as the vehicle and start the recorder with the car on: its VIN is read and the car is added here." })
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
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(20, 16, 20, 16)
            setBackgroundColor(if (now) Color.parseColor("#E8F5E9") else Color.parseColor("#F2F2F2")) }
        box.layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = 20 }
        box.addView(TextView(this).apply { textSize = 18f; text = (if (nick.isNotEmpty()) nick else c.getString("name")) + if (now) "   ● recording now" else "" })
        if (nick.isNotEmpty()) box.addView(TextView(this).apply { textSize = 14f; text = c.getString("name") })
        val dir = File(filesDir, folder)
        val data = if (dir.isDirectory) fmtSize(size(dir)) else "no data yet"
        box.addView(TextView(this).apply { textSize = 13f; typeface = android.graphics.Typeface.MONOSPACE
            text = "VIN ${c.getString("vin")}${if (c.optBoolean("check_ok")) "" else "  (check digit does not match)"}\n" +
                "year ${c.optInt("year")}  profile ${c.optString("profile").ifEmpty { "none matched (default used)" }}\n" +
                "first seen ${day(c.getString("first_seen"))} UTC\nlast seen  ${day(c.getString("last_seen"))} UTC\n" +
                "folder $folder: $data" })
        box.addView(Button(this).apply { text = "Rename"; isAllCaps = false; setOnClickListener { rename(c.getString("vin"), nick) } })
        return box
    }

    private fun rename(vin: String, current: String) {
        val input = EditText(this).apply { inputType = InputType.TYPE_CLASS_TEXT; setText(current); hint = "for example: my Prius" }
        AlertDialog.Builder(this).setTitle("Name for this car").setView(input)
            .setPositiveButton("Save") { _, _ ->
                try { mobile.Mobile.setNickname(filesDir.path, vin, input.text.toString()) } catch (e: Exception) { AppState.add("nickname not saved: ${e.message}") }
                render()
            }
            .setNegativeButton("Cancel", null).show()
    }
}
