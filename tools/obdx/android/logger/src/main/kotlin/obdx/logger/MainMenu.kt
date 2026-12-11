// MainMenu.kt: what the main screen's menu (the ☰ at the top right) lists, as plain data so the order can be tested. Three groups, each
// alphabetical by its first words, with a line between groups: what you do to the vehicle, what you do to the recorder, and the records
// (log, databases, build). A title is "Name: what it is for" so the first words are what the list is sorted and found by.
package obdx.logger

object MainMenu {
    const val CHECK_CAR = 2
    const val LIGHTS = 7
    const val VEHICLES = 5
    const val BACKGROUND = 3
    const val RELEASE = 6
    const val SIMULATE = 1
    const val AUTO_LOG = 9
    const val DATABASES = 4
    const val DIAGNOSTICS = 8

    /** One entry. [title] gets whether background use is already allowed (only that entry's wording changes). */
    data class Entry(val group: Int, val id: Int, val title: (backgroundAllowed: Boolean) -> String)

    // Vehicle: things about the car in front of you.   Recorder: how it runs.   Records: what it kept and why.
    val entries = listOf(
        Entry(1, CHECK_CAR) { "Check car: codes, VIN, readiness" },
        Entry(1, LIGHTS) { "Lights: reset a warning light" },
        Entry(1, VEHICLES) { "Vehicles: the garage" },
        Entry(2, BACKGROUND) { allowed -> if (allowed) "Background use: allowed ✓" else "Background use: allow it…" },
        Entry(2, RELEASE) { "Release the adapter: for another program" },
        Entry(2, SIMULATE) { "Simulate car: no Bluetooth, separate database" },
        Entry(3, AUTO_LOG) { "Auto start log: why it did or did not start" },
        Entry(3, DATABASES) { "Databases: sizes, delete" },
        Entry(3, DIAGNOSTICS) { "Diagnostics: build, readings, log" },
    )
}
