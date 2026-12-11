package obdx.logger

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class MainMenuTest {
    @Test fun eachGroupIsAlphabeticalWhateverTheBackgroundState() {
        for (allowed in listOf(false, true)) {
            for ((g, items) in MainMenu.entries.groupBy { it.group }) {
                val titles = items.map { it.title(allowed) }
                assertEquals("group $g with background allowed=$allowed", titles.sortedBy { it.lowercase() }, titles)
            }
        }
    }

    @Test fun groupsAreInOrderAndNotInterleaved() {
        val groups = MainMenu.entries.map { it.group }
        assertEquals(groups.sorted(), groups)
    }

    @Test fun everyEntryHasItsOwnIdAndNoTitleIsBlank() {
        val ids = MainMenu.entries.map { it.id }
        assertEquals(ids.size, ids.toSet().size)
        assertTrue(MainMenu.entries.all { it.title(false).isNotBlank() && it.title(true).isNotBlank() })
    }

    @Test fun everyTitleNamesItselfBeforeTheColon() {
        assertTrue(MainMenu.entries.all { ": " in it.title(false) || ": " in it.title(true) })
    }
}
