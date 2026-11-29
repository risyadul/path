package com.risyadul.path.replay

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** Below API 34 PixelCopy reads pixels back on the calling (main) thread, so replay never starts. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28])
class PathReplayApiLevelTest {
    @Test
    fun `replay is not installed below API 34 and reports why`() {
        PathReplay.optIn()
        PathReplay.install(ApplicationProvider.getApplicationContext<Application>())

        assertEquals(mapOf("unsupported_api" to 1L), PathReplay.stats())
        assertEquals(0, PathReplay.captureNanos().size)
    }
}
