package com.risyadul.path.internal

import com.risyadul.path.Path
import com.risyadul.path.PathConfig
import org.junit.After
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment

@RunWith(RobolectricTestRunner::class)
class PathTestHooksTest {
    private val config = PathConfig("wk_bench", "http://127.0.0.1:9")

    @After
    fun stop() {
        assertTrue(PathTestHooks.shutdown(TIMEOUT))
    }

    @Test
    fun shutdownLetsTheNextInitStartAFreshInstance() {
        assertTrue(PathTestHooks.shutdown(TIMEOUT))
        assertNull(Path.runtime.get())

        Path.init(RuntimeEnvironment.getApplication(), config)
        val first = checkNotNull(Path.runtime.get())
        repeat(100) { Path.track("Bench", mapOf("i" to it)) }
        assertTrue(PathTestHooks.awaitIdle(TIMEOUT))

        assertTrue(PathTestHooks.shutdown(TIMEOUT))
        Path.init(RuntimeEnvironment.getApplication(), config)
        assertNotSame(first, Path.runtime.get())
        assertFalse(KillSwitch.isTripped)
    }

    private companion object {
        const val TIMEOUT = 10_000L
    }
}
