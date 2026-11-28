package com.risyadul.path.autocapture

import com.risyadul.path.internal.MainThreadBudget
import com.risyadul.path.internal.NanoClock
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class MainThreadBudgetAccessTest {
    @Test
    fun autocaptureCanMeasureWithAnInjectedBudget() {
        var now = 0L
        val budget =
            MainThreadBudget(
                maxWindowPercent = 2.0,
                clock = NanoClock { now },
                mainThreadProvider = Thread::currentThread,
            )

        val report = measureCapture(maxCallNanos = 1L, budget = budget) { now++ }

        assertTrue(report.isMeasured)
        assertEquals(1L, report.elapsedNanos)
        assertFalse(report.isCallBudgetExceeded)
    }

    private inline fun measureCapture(
        maxCallNanos: Long,
        budget: MainThreadBudget = MainThreadBudget.shared,
        block: () -> Unit,
    ): MainThreadBudget.Report = budget.measure(maxCallNanos, block)
}
