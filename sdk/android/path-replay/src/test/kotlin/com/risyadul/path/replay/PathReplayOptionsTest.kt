package com.risyadul.path.replay

import org.junit.Assert.assertEquals
import org.junit.Test

class PathReplayOptionsTest {
    @Test
    fun `default capture budget is the release budget`() {
        assertEquals(4, PathReplayOptions().maxCaptureMillis)
    }

    @Test
    fun `capture budget inside the range is kept`() {
        assertEquals(16, PathReplayOptions(maxCaptureMillis = 16).maxCaptureMillis)
        assertEquals(8, PathReplayOptions(maxCaptureMillis = 8).maxCaptureMillis)
    }

    @Test
    fun `capture budget outside the range is clamped`() {
        assertEquals(4, PathReplayOptions(maxCaptureMillis = 0).maxCaptureMillis)
        assertEquals(16, PathReplayOptions(maxCaptureMillis = 1_000).maxCaptureMillis)
    }

    @Test
    fun `main thread budget defaults to two percent and is clamped`() {
        assertEquals(2, PathReplayOptions().mainThreadBudgetPercent)
        assertEquals(10, PathReplayOptions(mainThreadBudgetPercent = 10).mainThreadBudgetPercent)
        assertEquals(2, PathReplayOptions(mainThreadBudgetPercent = 0).mainThreadBudgetPercent)
        assertEquals(10, PathReplayOptions(mainThreadBudgetPercent = 40).mainThreadBudgetPercent)
    }
}
