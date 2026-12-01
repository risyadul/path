package com.risyadul.path.autocapture.internal

import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.View
import android.widget.FrameLayout
import androidx.fragment.app.DialogFragment
import androidx.fragment.app.Fragment
import androidx.fragment.app.FragmentActivity
import com.risyadul.path.autocapture.PathScreen
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import java.time.Duration

@RunWith(RobolectricTestRunner::class)
class ScreenTrackerTest {
    private val emitted = ArrayList<Pair<Long, String>>()
    private var now = 1_000L
    private val tracker =
        ScreenTracker(Handler(Looper.getMainLooper()), emit = { at, name -> emitted.add(at to name) }, clock = { now })
    private val looper = shadowOf(Looper.getMainLooper())

    @Test
    fun onlyTheLastCandidateWithin100MsIsRecordedWithItsOwnTime() {
        tracker.propose("HostActivity")
        now += 30
        tracker.propose("Orders")
        looper.idleFor(Duration.ofMillis(99))
        assertTrue(emitted.isEmpty())

        looper.idleFor(Duration.ofMillis(1))

        assertEquals(listOf(1_030L to "Orders"), emitted)
    }

    @Test
    fun candidatesFurtherApartAreAllRecorded() {
        tracker.propose("A")
        looper.idleFor(Duration.ofMillis(150))
        tracker.propose("B")
        looper.idleFor(Duration.ofMillis(150))

        assertEquals(listOf("A", "B"), emitted.map { it.second })
    }

    @Test
    fun navigationNamesWinWhenTheirActivityResumes() {
        val activity = Robolectric.buildActivity(FragmentActivity::class.java).setup().get()
        tracker.onNavigation(activity, "orders/{id}")
        looper.idleFor(Duration.ofMillis(150))
        tracker.proposeActivity(activity, "FragmentActivity")
        looper.idleFor(Duration.ofMillis(150))

        assertEquals(listOf("orders/{id}", "orders/{id}"), emitted.map { it.second })
    }

    @Test
    fun namesComeFromTheAnnotationThenTheNamerThenTheClass() {
        val names = ScreenNames { screen -> if (screen is PlainFragment) "Named" else null }

        assertEquals("Checkout", names.nameOf(CheckoutFragment()))
        assertEquals("Named", names.nameOf(PlainFragment()))
        assertEquals("OtherFragment", ScreenNames(null).nameOf(OtherFragment()))
    }

    @Test
    fun resumedFragmentsReplaceTheirActivityAndDialogsAreNotScreens() {
        val controller = Robolectric.buildActivity(HostActivity::class.java)
        OptionalHooks
            .fragments(javaClass.classLoader, tracker, ScreenNames(null), null)
            ?.register(controller.get())
        controller.setup()
        tracker.proposeActivity(controller.get(), "HostActivity")
        controller
            .get()
            .supportFragmentManager
            .beginTransaction()
            .add(HOST_ID, CheckoutFragment())
            .commitNow()
        looper.idleFor(Duration.ofMillis(150))

        CheckoutDialog().show(controller.get().supportFragmentManager, "dialog")
        looper.idleFor(Duration.ofMillis(150))

        assertEquals(listOf("Checkout"), emitted.map { it.second })
    }

    /** Play services' lifecycle fragment, for example: no view, so not a screen. */
    @Test
    fun headlessFragmentsAreNotScreens() {
        val controller = hostWithHooks()
        controller
            .get()
            .supportFragmentManager
            .beginTransaction()
            .add(HOST_ID, CheckoutFragment())
            .commitNow()
        looper.idleFor(Duration.ofMillis(150))

        controller
            .get()
            .supportFragmentManager
            .beginTransaction()
            .add(OtherFragment(), "headless")
            .commitNow()
        looper.idleFor(Duration.ofMillis(150))

        assertEquals(listOf("Checkout"), emitted.map { it.second })
    }

    /**
     * A host such as NavHostFragment reports its resume after the Fragment it shows; the shown
     * one is the screen, also two levels down.
     */
    @Test
    fun hostFragmentsYieldToTheScreenTheyShow() {
        val controller = hostWithHooks()
        controller
            .get()
            .supportFragmentManager
            .beginTransaction()
            .add(HOST_ID, HostFragment { HostFragment { CheckoutFragment() } })
            .commitNow()
        looper.idleFor(Duration.ofMillis(150))

        assertEquals(listOf("Checkout"), emitted.map { it.second })
    }

    @Test
    fun aHostShowingNothingIsItsOwnScreen() {
        val controller = hostWithHooks()
        controller
            .get()
            .supportFragmentManager
            .beginTransaction()
            .add(HOST_ID, HostFragment(child = null))
            .commitNow()
        looper.idleFor(Duration.ofMillis(150))

        assertEquals(listOf("HostFragment"), emitted.map { it.second })
    }

    private fun hostWithHooks(): org.robolectric.android.controller.ActivityController<HostActivity> {
        val controller = Robolectric.buildActivity(HostActivity::class.java)
        OptionalHooks
            .fragments(javaClass.classLoader, tracker, ScreenNames(null), null)
            ?.register(controller.get())
        controller.setup()
        looper.idleFor(Duration.ofMillis(150))
        emitted.clear()
        return controller
    }

    /** Adds its child in onCreate, as NavHostFragment adds its start destination. */
    class HostFragment(
        private val child: (() -> Fragment)?,
    ) : Fragment() {
        constructor() : this(null)

        override fun onCreate(savedInstanceState: Bundle?) {
            super.onCreate(savedInstanceState)
            val next = child ?: return
            childFragmentManager.beginTransaction().add(CHILD_ID, next()).commit()
        }

        override fun onCreateView(
            inflater: android.view.LayoutInflater,
            container: android.view.ViewGroup?,
            savedInstanceState: Bundle?,
        ): View = FrameLayout(inflater.context).apply { id = CHILD_ID }
    }

    class HostActivity : FragmentActivity() {
        override fun onCreate(savedInstanceState: Bundle?) {
            super.onCreate(savedInstanceState)
            setContentView(FrameLayout(this).apply { id = HOST_ID })
        }
    }

    @PathScreen("Checkout")
    class CheckoutFragment : Fragment() {
        override fun onCreateView(
            inflater: android.view.LayoutInflater,
            container: android.view.ViewGroup?,
            savedInstanceState: Bundle?,
        ): View = FrameLayout(inflater.context)
    }

    class PlainFragment : Fragment()

    class OtherFragment : Fragment()

    class CheckoutDialog : DialogFragment()

    private companion object {
        const val HOST_ID = 0x7f0a0001
        const val CHILD_ID = 0x7f0a0002
    }
}
