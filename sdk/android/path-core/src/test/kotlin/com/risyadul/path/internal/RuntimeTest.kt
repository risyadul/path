package com.risyadul.path.internal

import android.app.Application
import com.risyadul.path.Path
import com.risyadul.path.PathConfig
import com.risyadul.path.internal.store.EventStore
import com.risyadul.path.internal.store.OptOutMarker
import com.risyadul.path.internal.store.PathDatabase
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

    @Test
    fun optOutStillWorksAfterTheKillSwitchTrips() {
        val runtime = Runtime(application, PathConfig("wk", "http://127.0.0.1:9"))
        runtime.start()
        assertTrue(runtime.awaitBooted(5_000))
        runtime.submit(Command.OptIn)
        runtime.submit(Command.Track(System.currentTimeMillis(), "Queued", null))
        eventually { readDatabase { EventStore(it).count() } == 1L }

        KillSwitch.trip(IllegalStateException("internal"))
        assertTrue(runtime.awaitStopped(5_000))
        Path.runtime.set(runtime)
        try {
            Path.optOut()
        } finally {
            Path.runtime.set(null)
        }

        eventually { OptOutMarker.at(application).isPresent }
        eventually { readDatabase { it.kvGet("consent.opted_in") } == "0" }
        assertEquals(0L, readDatabase { EventStore(it).count() })
    }

    @Test
    fun aStartupWithTheMarkerStaysOptedOut() {
        val first = Runtime(application, PathConfig("wk", "http://127.0.0.1:9"))
        first.start()
        assertTrue(first.awaitBooted(5_000))
        first.submit(Command.OptIn)
        eventually { readDatabase { it.kvGet("consent.opted_in") } == "1" }
        first.shutdown()
        assertTrue(first.awaitStopped(5_000))
        OptOutMarker.at(application).set(true)

        val second = Runtime(application, PathConfig("wk", "http://127.0.0.1:9"))
        second.start()
        assertTrue(second.awaitBooted(5_000))

        assertFalse(second.isRecording)
        assertEquals("0", readDatabase { it.kvGet("consent.opted_in") })
        second.shutdown()
        assertTrue(second.awaitStopped(5_000))
    }

    private fun <T> readDatabase(block: (PathDatabase) -> T): T {
        val database = PathDatabase(application)
        return try {
            block(database)
        } finally {
            database.close()
        }
    }

    private fun eventually(condition: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 5_000
        while (!condition()) {
            check(System.currentTimeMillis() < deadline) { "condition not met in time" }
            Thread.sleep(5)
        }
    }

    private fun callbackCount(): Int =
        ReflectionHelpers.getField<List<*>>(application, "mActivityLifecycleCallbacks").size
}
