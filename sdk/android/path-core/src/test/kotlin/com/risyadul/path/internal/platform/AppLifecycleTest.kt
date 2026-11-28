package com.risyadul.path.internal.platform

import android.app.Activity
import android.app.Application
import com.risyadul.path.internal.KillSwitch
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.util.ReflectionHelpers

@RunWith(RobolectricTestRunner::class)
class AppLifecycleTest {
    private val application: Application = RuntimeEnvironment.getApplication()
    private val changes = ArrayList<Boolean>()
    private val lifecycle = AppLifecycle(application) { changes.add(it) }

    @After
    fun tearDown() {
        lifecycle.unregister()
        KillSwitch.resetForTest()
    }

    @Test
    fun reportsForegroundOnTheFirstStartAndBackgroundOnTheLastStop() {
        lifecycle.register()
        val first = Robolectric.buildActivity(Activity::class.java).setup()
        val second = Robolectric.buildActivity(Activity::class.java).setup()
        first.pause().stop()
        second.pause().stop()

        assertEquals(listOf(true, false), changes)
    }

    @Test
    fun aConfigurationChangeIsNotABackgroundTrip() {
        lifecycle.register()
        val first = Robolectric.buildActivity(Activity::class.java).setup().get()
        ReflectionHelpers.setField(first, "mChangingConfigurations", true)
        lifecycle.onActivityStopped(first)
        val recreated = Robolectric.buildActivity(Activity::class.java).get()
        lifecycle.onActivityStarted(recreated)
        lifecycle.onActivityStopped(recreated)

        assertEquals(listOf(true, false), changes)
    }

    @Test
    fun aStopWithoutAKnownStartStillReportsBackground() {
        lifecycle.register()
        lifecycle.onActivityStopped(Robolectric.buildActivity(Activity::class.java).get())
        assertEquals(listOf(false), changes)
    }

    @Test
    fun unregisteredCallbacksReportNothing() {
        lifecycle.register()
        lifecycle.unregister()
        Robolectric.buildActivity(Activity::class.java).setup()
        assertEquals(emptyList<Boolean>(), changes)
    }

    @Test
    fun aTrippedKillSwitchSilencesTheCallbacks() {
        lifecycle.register()
        KillSwitch.trip(IllegalStateException("internal"))
        Robolectric.buildActivity(Activity::class.java).setup()
        assertEquals(emptyList<Boolean>(), changes)
    }
}
