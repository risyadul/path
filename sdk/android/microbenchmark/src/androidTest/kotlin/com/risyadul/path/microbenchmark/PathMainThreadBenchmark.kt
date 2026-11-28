package com.risyadul.path.microbenchmark

import android.app.Application
import androidx.benchmark.junit4.BenchmarkRule
import androidx.benchmark.junit4.measureRepeatedOnMainThread
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.risyadul.path.Path
import com.risyadul.path.PathConfig
import com.risyadul.path.internal.PathTestHooks
import org.junit.After
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Main-thread cost of the calls apps make on the UI thread. Path is initialized but opted out
 * (a fresh install), so the worker only drains the queue; the measured part is the caller's:
 * timestamp, argument copy and the lock-free hand-off. The queue is drained outside the timed
 * region so it never fills up and turns calls into cheaper drops.
 */
@RunWith(AndroidJUnit4::class)
class PathMainThreadBenchmark {
    @get:Rule
    val benchmark = BenchmarkRule()

    private val application =
        InstrumentationRegistry.getInstrumentation().targetContext.applicationContext as Application
    private val config = PathConfig("wk_benchmark", "http://127.0.0.1:9")
    private val properties = mapOf("button" to "pay", "amount" to 120_000, "paid" to true)

    @After
    fun stopPath() {
        check(PathTestHooks.shutdown(TIMEOUT_MILLIS)) { "Path did not stop" }
    }

    /** Cold `Path.init`: each iteration stops the previous instance outside the timed region. */
    @Test
    fun init() {
        check(PathTestHooks.shutdown(TIMEOUT_MILLIS))
        benchmark.measureRepeatedOnMainThread {
            Path.init(application, config)
            runWithTimingDisabled { check(PathTestHooks.shutdown(TIMEOUT_MILLIS)) }
        }
    }

    @Test
    fun track() {
        Path.init(application, config)
        var calls = 0
        benchmark.measureRepeatedOnMainThread {
            Path.track("Order Created", properties)
            if (++calls % DRAIN_EVERY == 0) runWithTimingDisabled { PathTestHooks.awaitIdle(TIMEOUT_MILLIS) }
        }
    }

    @Test
    fun screen() {
        Path.init(application, config)
        var calls = 0
        benchmark.measureRepeatedOnMainThread {
            Path.screen("Checkout")
            if (++calls % DRAIN_EVERY == 0) runWithTimingDisabled { PathTestHooks.awaitIdle(TIMEOUT_MILLIS) }
        }
    }

    private companion object {
        const val TIMEOUT_MILLIS = 30_000L
        const val DRAIN_EVERY = 1_000
    }
}
