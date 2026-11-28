package com.risyadul.path.microbenchmark

import android.app.Application
import android.os.SystemClock
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.risyadul.path.Path
import com.risyadul.path.PathConfig
import com.risyadul.path.internal.PathTestHooks
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The release gate from the performance rules: a cold `Path.init` costs at most 2 ms on the main
 * thread. Uses the median of several cold starts so one scheduler hiccup does not fail the run.
 */
@RunWith(AndroidJUnit4::class)
class PathInitBudgetTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val application = instrumentation.targetContext.applicationContext as Application
    private val config = PathConfig("wk_benchmark", "http://127.0.0.1:9")

    @Test
    fun coldInitStaysWithinTwoMillisecondsOnTheMainThread() {
        val samples =
            List(RUNS) {
                check(PathTestHooks.shutdown(TIMEOUT_MILLIS))
                var elapsed = 0L
                instrumentation.runOnMainSync {
                    val start = SystemClock.elapsedRealtimeNanos()
                    Path.init(application, config)
                    elapsed = SystemClock.elapsedRealtimeNanos() - start
                }
                elapsed
            }
        check(PathTestHooks.shutdown(TIMEOUT_MILLIS))
        val median = samples.sorted()[RUNS / 2]
        assertTrue("median cold init ${median / NANOS_PER_MICRO} µs exceeds 2 ms", median <= BUDGET_NANOS)
    }

    private companion object {
        const val RUNS = 21
        const val TIMEOUT_MILLIS = 30_000L
        const val BUDGET_NANOS = 2_000_000L
        const val NANOS_PER_MICRO = 1_000L
    }
}
