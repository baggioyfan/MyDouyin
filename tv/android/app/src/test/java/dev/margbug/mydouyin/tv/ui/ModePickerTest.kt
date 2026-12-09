package dev.margbug.mydouyin.tv.ui

import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Mode
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** Mode picker lays out all modes (including Mode.FANQIE and the last mode) eagerly in centered rows (#385). */
class ModePickerTest {
    @Test
    fun tvViewportsFitAllModesInTwoCenteredRowsWithinViewportWidth() {
        val modes = Mode.entries
        assertTrue(Mode.FANQIE in modes)
        for (viewportWidth in listOf(640.dp, 853.dp, 960.dp)) {
            val available = viewportWidth - 16.dp
            val rows = modePickerRows(modes, available)
            assertEquals("viewport=$viewportWidth", 2, rows.size)
            assertEquals("viewport=$viewportWidth row0", 5, rows[0].size)
            assertEquals("viewport=$viewportWidth row1", modes.size - 5, rows[1].size)
            assertEquals("viewport=$viewportWidth flatten", modes, rows.flatten())
            assertEquals("viewport=$viewportWidth last mode present", modes.last(), rows.last().last())
            val maxRowWidth = rows.maxOf { row ->
                MODE_PICKER_CARD_WIDTH.value * row.size + MODE_PICKER_H_SPACING.value * (row.size - 1)
            }
            assertTrue("viewport=$viewportWidth rowWidth=$maxRowWidth > $available", maxRowWidth <= available.value)
        }
    }

    @Test
    fun narrowTouchViewportsWrapWithoutHorizontalOverflow() {
        val modes = Mode.entries
        val compactRows = modePickerRows(modes, 320.dp)
        assertEquals(2, compactRows.first().size)
        assertEquals(modes, compactRows.flatten())

        val phoneRows = modePickerRows(modes, 372.dp)
        assertEquals(3, phoneRows.first().size)
        assertEquals(modes, phoneRows.flatten())
    }

    @Test
    fun initialFocusTargetsCurrentModeIncludingLastModeAndFallsBackToFirst() {
        val modes = Mode.entries
        for (m in modes) {
            assertEquals(m, modePickerInitialFocusMode(modes, m))
        }
        assertEquals(Mode.FANQIE, modePickerInitialFocusMode(modes, Mode.FANQIE))
        assertEquals(Mode.TVBOX, modePickerInitialFocusMode(listOf(Mode.TVBOX, Mode.BILI), Mode.FANQIE))
        assertEquals(null, modePickerInitialFocusMode(emptyList(), Mode.FANQIE))
    }
}
