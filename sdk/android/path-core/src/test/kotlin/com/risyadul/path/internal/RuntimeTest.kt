package com.risyadul.path.internal

import android.app.Application
import com.risyadul.path.PathConfig
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.util.ReflectionHelpers

@RunWith(RobolectricTestRunner::class)
class RuntimeTest {
    private val application: Application = RuntimeEnvironment.getApplication()

    @Before
    @After
    fun resetSwitch() {
        KillSwitch.resetForTest()
    }

    @Test
    fun aKillSwitchTripUnregistersCallbacksAndClosesTheDatabase() {
        val before = callbackCount()
        val runtime = Runtime(application, PathConfig("wk", "http://127.0.0.1:9"))
        runtime.start()
        assertTrue(runtime.awaitBooted(5_000))
        assertTrue(callbackCount() > before)

        KillSwitch.trip(IllegalStateException("internal"))

        assertTrue(runtime.awaitStopped(5_000))
        assertFalse(runtime.isDatabaseOpen)
        assertEquals(before, callbackCount())
    }

    @Test
    fun shutdownStopsAnInstanceWithoutTrippingTheKillSwitch() {
        val runtime = Runtime(application, PathConfig("wk", "http://127.0.0.1:9"))
        runtime.start()
        assertTrue(runtime.awaitBooted(5_000))

        runtime.shutdown()

        assertTrue(runtime.awaitStopped(5_000))
        assertFalse(runtime.isDatabaseOpen)
        assertFalse(KillSwitch.isTripped)
    }

    private fun callbackCount(): Int =
        ReflectionHelpers.getField<List<*>>(application, "mActivityLifecycleCallbacks").size
}
