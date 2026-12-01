package com.risyadul.path.replay

import org.junit.Assert.assertEquals
import org.junit.Test

class PathReplayOptionsTest {
    @Test
    fun `default capture budget is the release budget`() {
        assertEquals(8, PathReplayOptions().maxCaptureMillis)
    }

    @Test
    fun `capture budget inside the range is kept`() {
        assertEquals(16, PathReplayOptions(maxCaptureMillis = 16).maxCaptureMillis)
        assertEquals(12, PathReplayOptions(maxCaptureMillis = 12).maxCaptureMillis)
    }

    @Test
    fun `capture budget outside the range is clamped`() {
        assertEquals(8, PathReplayOptions(maxCaptureMillis = 0).maxCaptureMillis)
        assertEquals(16, PathReplayOptions(maxCaptureMillis = 1_000).maxCaptureMillis)
    }

    @Test
    fun `main thread budget defaults to five percent and is clamped`() {
        assertEquals(5, PathReplayOptions().mainThreadBudgetPercent)
        assertEquals(10, PathReplayOptions(mainThreadBudgetPercent = 10).mainThreadBudgetPercent)
        assertEquals(5, PathReplayOptions(mainThreadBudgetPercent = 0).mainThreadBudgetPercent)
        assertEquals(10, PathReplayOptions(mainThreadBudgetPercent = 40).mainThreadBudgetPercent)
    }
}
