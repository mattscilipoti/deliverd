package obdx.logger

import org.junit.Assert.assertEquals
import org.junit.Test

class AutoLogTest {
    @Test fun newestFirstReversesAndDropsBlankLines() {
        assertEquals(listOf("c", "b", "a"), AutoLog.newestFirst("a\nb\n\nc\n"))
    }

    @Test fun aLongFileIsCutToItsNewestLines() {
        val text = (1..10).joinToString("\n") { "line $it" }
        assertEquals(listOf("line 10", "line 9", "line 8"), AutoLog.newestFirst(text, 3))
    }

    @Test fun anEmptyFileHasNoLines() = assertEquals(emptyList<String>(), AutoLog.newestFirst(""))
}
