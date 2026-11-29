package com.risyadul.path.replay

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * Replay needs API 28: before it a window PixelCopy includes dialog surface insets and pixels
 * would not line up with the masks. Below API 34 the copy is requested off the main thread.
 */
@RunWith(RobolectricTestRunner::class)
class PathReplayApiLevelTest {
    @Test
    @Config(sdk = [27])
    fun `replay is not installed below API 28 and reports why`() {
        PathReplay.optIn()
        PathReplay.install(ApplicationProvider.getApplicationContext<Application>())

        assertEquals(mapOf("unsupported_api" to 1L), PathReplay.stats())
        assertEquals(0, PathReplay.captureNanos().size)
    }

    @Test
    @Config(sdk = [28, 33])
    fun `replay installs from API 28`() {
        PathReplay.install(ApplicationProvider.getApplicationContext<Application>())

        val stats = PathReplay.stats()
        assertTrue(stats.toString(), stats.isNotEmpty())
        assertFalse(stats.containsKey("unsupported_api"))
    }
}
