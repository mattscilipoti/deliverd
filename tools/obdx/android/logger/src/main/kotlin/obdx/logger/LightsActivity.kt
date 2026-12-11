// LightsActivity.kt: the "Lights" menu: how to put out a warning light, one entry per light. First entry: tire pressure (TPMS).
// It sends NOTHING to the car. The Prius v's TPMS reset is a physical switch, not an OBD command: no routine was found that a
// generic reader can send (Toyota's own tool, Techstream, does the registration), so this screen is a checklist taken from the
// owner's manual, not a button that writes to the car. Clearing the check-engine light (OBD mode 04) would be a real write
// (it also erases freeze-frame data and resets the readiness monitors, which fails an emissions inspection for a while); it is
// listed but not built, until you decide you want it.
package obdx.logger

import android.app.Activity
import android.graphics.Color
import android.graphics.Typeface
import android.os.Bundle
import android.view.ViewGroup
import android.view.WindowInsets
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView

class LightsActivity : Activity() {
    private fun dp(n: Int) = (n * resources.displayMetrics.density).toInt() // sizes in dp, so they scale with the screen
    private lateinit var col: LinearLayout
    private val ink = Color.parseColor("#4A4A4A")

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(dp(16), dp(16), dp(16), dp(16)) }
        col.setOnApplyWindowInsetsListener { v, insets ->
            val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
            v.setPadding(dp(16) + bars.left, dp(16) + bars.top, dp(16) + bars.right, dp(16) + bars.bottom)
            WindowInsets.CONSUMED
        }
        setContentView(ScrollView(this).apply { addView(col) })
        menu()
    }

    private fun text(t: String, size: Float, bold: Boolean = false, color: Int = Color.BLACK) = TextView(this).apply {
        text = t; textSize = size; setTextColor(color); setPadding(dp(0), dp(12), dp(0), dp(12)); if (bold) setTypeface(typeface, Typeface.BOLD)
    }

    private fun back(label: String, f: () -> Unit) = Button(this).apply { minHeight = dp(48); text = label; isAllCaps = false; setOnClickListener { f() } }

    // The car the lights are for, as (profile id, name): the one being recorded, else the one chosen on the main screen, else (Auto) the
    // last car recorded, found through the garage by its database folder. ("", "no car yet") when none is known.
    private fun activeCar(): Pair<String, String> {
        val names = mobile.Mobile.dialects().lines().filter { it.contains('\t') }.associate { it.substringBefore('\t') to it.substringAfter('\t') }
        fun named(id: String) = id to (names[id] ?: id)
        if (AppState.engine != null && !AppState.simulated && AppState.vehicle.isNotEmpty()) {
            return AppState.vehicle to (AppState.carName.ifEmpty { names[AppState.vehicle] ?: AppState.vehicle })
        }
        val prefs = getSharedPreferences("MainActivity", MODE_PRIVATE)
        val chosen = prefs.getString("vehicle", "") ?: ""
        if (chosen.isNotEmpty() && chosen != RecorderService.AUTO) {
            try { val v = org.json.JSONObject(mobile.Mobile.vehicleByID(filesDir.path, chosen)); return v.getString("dialect") to v.optString("nickname").ifEmpty { v.getString("name") } }
            catch (e: Exception) { /* not a garage vehicle: an older choice, which was a dialect id */ }
            return named(chosen)
        }
        val folder = prefs.getString("last_folder", "") ?: ""
        if (folder.isEmpty()) return "" to "no car yet"
        try {
            val cars = org.json.JSONArray(mobile.Mobile.garage(filesDir.path))
            for (i in 0 until cars.length()) {
                val c = cars.getJSONObject(i)
                if (c.getString("folder") == folder) return c.getString("dialect") to c.optString("nickname").ifEmpty { c.getString("name") }
            }
        } catch (e: Exception) { /* no garage: fall back to the folder's name */ }
        return named(if (folder == "db") "prius-v" else folder.removePrefix("db-"))
    }

    private fun menu() {
        col.removeAllViews()
        col.addView(back("← Back") { finish() })
        col.addView(text("Lights", 24f, true))
        col.addView(text("How to put a warning light out. Nothing here sends anything to the car.", 16f, color = ink))
        val car = activeCar()
        col.addView(text("Active car: ${car.second}", 16f, color = ink))
        // A light is offered only for a car whose reset procedure is known (the steps below are the Prius v's); for any other car the
        // entry is switched off and says why, rather than showing another car's steps.
        val tpmsKnown = car.first.startsWith("prius-v")
        col.addView(Button(this).apply { minHeight = dp(48);
            text = if (tpmsKnown) "Tire pressure (TPMS)" else "Tire pressure (TPMS): no procedure for this car"
            isAllCaps = false; textSize = 20f; isEnabled = tpmsKnown; setOnClickListener { tpms() }
        })
        col.addView(Button(this).apply { minHeight = dp(48); text = "Check engine (clear codes): not built"; isAllCaps = false; textSize = 16f; isEnabled = false })
        col.addView(text("Check engine is not built because clearing codes is a write to the car: it erases freeze-frame data and resets the readiness monitors (an emissions inspection fails until they set again), and the light returns if the fault is still there.", 14f, color = ink))
    }

    private fun tpms() {
        col.removeAllViews()
        col.addView(back("← Lights") { menu() })
        col.addView(text("Tire pressure light", 24f, true))
        col.addView(text("This cannot be done over the OBD port. On the Prius v it is a switch in the car (2012 owner's manual, TPMS reset): no command a generic reader can send was found, and Toyota's own tool (Techstream) is needed to register new sensors.", 16f, color = ink))
        col.addView(text("Steps for the 2012 Prius v", 20f, true))
        val steps = listOf(
            "Set all four tires to the cold pressure on the door-jamb label (not the spare). Do not press the switch before this.",
            "Turn the power to ON (ignition on; engine need not run).",
            "Press and hold the tire pressure warning reset switch until the warning light blinks 3 times (about 3 seconds or more).",
            "Release it. Do not switch the car off until the blinking stops: turning it off cancels the reset, and you press the switch again.",
            "Drive normally. The light can take up to about an hour of driving to go out.",
            "If it blinks at start-up, or stays on after this, a sensor is not being heard (often a flat sensor battery) or the TPMS has a fault: it needs a shop (new sensor IDs must be registered with Techstream).")
        steps.forEachIndexed { i, s -> col.addView(text("${i + 1}.  $s", 18f)) }
        col.addView(text("Where the switch is, and whether it differs on your car, is in the owner's manual (not checked here). Other cars (Miata, Elantra, Encore): no procedure was looked up.", 14f, color = ink))
        col.addView(text("Source: 2012 Toyota Prius v owner's manual, TPMS reset (attachments.priuschat.com copy); Toyota service bulletins on the TPMS initialisation.", 13f, color = ink))
    }
}
