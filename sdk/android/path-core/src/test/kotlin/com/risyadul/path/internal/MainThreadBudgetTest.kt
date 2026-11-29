package com.risyadul.path.internal

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertSame
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.concurrent.FutureTask

class MainThreadBudgetTest {
    private var now = 0L

    @Test
    fun tapsAndReplayShareOneRollingBudgetAndKeepTheirOwnCallVerdicts() {
        val budget = budget()

        repeat(4) {
            assertFalse(spend(budget, REPLAY_LIMIT).isCallBudgetExceeded)
            assertFalse(spend(budget, TAP_LIMIT, TAP_LIMIT).isCallBudgetExceeded)
            now += 10 * MS
        }
        val replay = spend(budget, 2 * MS)
        assertTrue(replay.isMeasured)
        assertEquals(2 * MS, replay.elapsedNanos)
        assertEquals(20 * MS, replay.rollingNanos)
        assertFalse(replay.isCallBudgetExceeded)
        assertFalse(replay.isRollingBudgetExceeded)

        val tap = spend(budget, TAP_LIMIT + 1, TAP_LIMIT)
        assertTrue(tap.isCallBudgetExceeded)
        assertTrue(tap.isRollingBudgetExceeded)
        assertFalse(replay.isCallBudgetExceeded)
        assertFalse(replay.isRollingBudgetExceeded)
        assertTrue(budget.isRollingBudgetExceeded())
    }

    @Test
    fun raisedWindowPercentAllowsMoreWorkBeforeTheRollingBudgetIsExceeded() {
        val budget = budget()
        budget.setMaxWindowPercent(10.0)

        val withinTen = spend(budget, 90 * MS, limit = SECOND)
        assertFalse(withinTen.isRollingBudgetExceeded)

        val overTen = spend(budget, 20 * MS, limit = SECOND)
        assertTrue(overTen.isRollingBudgetExceeded)
    }

    @Test
    fun manyTinyCallsAreChargedByDuration() {
        val budget = budget()
        repeat(3) {
            repeat(400) {
                val report = spend(budget, 2_000, TAP_LIMIT)
                assertFalse(report.isRollingBudgetExceeded)
                assertFalse(report.isCallBudgetExceeded)
                now += 2_498_000
            }
        }
        assertEquals(800_000L, spend(budget, 0).rollingNanos)
    }

    @Test
    fun nestedCallsRunWithTheirOwnVerdictAndAreChargedOnce() {
        val budget = budget()
        spend(budget, 14 * MS)
        val outer =
            budget.measure(REPLAY_LIMIT) {
                now += 3 * MS
                val inner = spend(budget, 3 * MS, TAP_LIMIT)
                assertTrue(inner.isCallBudgetExceeded)
                assertFalse(inner.isRollingBudgetExceeded)
                assertEquals(20 * MS, inner.rollingNanos)
                assertFalse(budget.isRollingBudgetExceeded())
                now++
                assertTrue(budget.isRollingBudgetExceeded())
            }

        assertEquals(6 * MS + 1, outer.elapsedNanos)
        assertEquals(20 * MS + 1, outer.rollingNanos)
        assertTrue(outer.isCallBudgetExceeded)
        assertTrue(outer.isRollingBudgetExceeded)
    }

    @Test
    fun aNestedExceptionPropagatesAndRestoresDepthForTheNextCall() {
        val budget = budget()
        val failure = IllegalArgumentException("capture failed")

        val thrown =
            assertThrows(IllegalArgumentException::class.java) {
                budget.measure(REPLAY_LIMIT) {
                    now += 1 * MS
                    budget.measure(TAP_LIMIT) {
                        now += 20 * MS
                        throw failure
                    }
                }
            }

        assertSame(failure, thrown)
        val next = spend(budget, 1)
        assertEquals(21 * MS + 1, next.rollingNanos)
        assertTrue(next.isRollingBudgetExceeded)
        assertFalse(next.isCallBudgetExceeded)
    }

    @Test
    fun measurementBookkeepingIsChargedAfterTheReport() {
        val budget = tickingBudget()

        val first = budget.measure(10) {}
        assertEquals(10L, first.rollingNanos)
        assertFalse(first.isCallBudgetExceeded)
        assertFalse(first.isRollingBudgetExceeded)

        val second = budget.measure(10) {}
        assertEquals(30L, second.rollingNanos)
        assertFalse(second.isCallBudgetExceeded)
        assertTrue(second.isRollingBudgetExceeded)
    }

    @Test
    fun standaloneRollingCheckChargesItsBookkeeping() {
        val budget = tickingBudget()

        assertFalse(budget.isRollingBudgetExceeded())
        val next = budget.measure(10) {}
        assertEquals(20L, next.rollingNanos)
        assertTrue(next.isRollingBudgetExceeded)
    }

    @Test
    fun nestedStatusBookkeepingIsIncludedOnlyInTheOuterCall() {
        val budget = tickingBudget()
        val outer =
            budget.measure(20) {
                assertFalse(budget.isRollingBudgetExceeded())
            }
        assertEquals(20L, outer.rollingNanos)
        assertFalse(outer.isCallBudgetExceeded)
    }

    @Test
    fun backwardClockDoesNotChargeNegativeTimeOrReopenRecordedTime() {
        val budget = budget(windowPercent = 0.0)
        assertEquals(4 * MS, spend(budget, 4 * MS).rollingNanos)

        val backward = spend(budget, -2 * MS, 0)
        assertEquals(0L, backward.elapsedNanos)
        assertEquals(4 * MS, backward.rollingNanos)
        assertFalse(backward.isCallBudgetExceeded)

        assertEquals(4 * MS, spend(budget, 1 * MS).rollingNanos)
        assertEquals(5 * MS, spend(budget, 2 * MS).rollingNanos)
        now = SECOND + BUCKET
        assertFalse(budget.isRollingBudgetExceeded())
        now = 0
        assertFalse(budget.isRollingBudgetExceeded())
    }

    @Test
    fun bucketBoundarySplitsWorkAndProratesOnlyTheOldestBucket() {
        val budget = budget()
        budget.measure(0) {}
        now = BUCKET - 2 * MS
        assertEquals(6 * MS, spend(budget, 6 * MS).rollingNanos)

        now = SECOND
        assertEquals(6 * MS, spend(budget, 0).rollingNanos)
        now = SECOND + BUCKET / 2
        assertEquals(5 * MS, spend(budget, 0).rollingNanos)
        now = SECOND + BUCKET
        assertEquals(4 * MS, spend(budget, 0).rollingNanos)
        now = SECOND + 2 * BUCKET
        assertEquals(0L, spend(budget, 0).rollingNanos)
    }

    @Test
    fun worstCaseProrationCanFlipTheVerdictInEitherDirectionAtTheTwoPercentLimit() {
        val quarterBucket = BUCKET / 4
        val newerWork = 20 * MS - quarterBucket

        val overestimate = estimateWithOldestHalfOccupied(0L, newerWork + 1)
        val exactWhenOldWorkHasExpired = newerWork + 1
        assertEquals(quarterBucket, overestimate.rollingNanos - exactWhenOldWorkHasExpired)
        assertTrue(exactWhenOldWorkHasExpired < 20 * MS)
        assertTrue(overestimate.isRollingBudgetExceeded)

        val underestimate = estimateWithOldestHalfOccupied(BUCKET / 2, newerWork)
        val exactWhenOldWorkIsRetained = newerWork + BUCKET / 2
        assertEquals(quarterBucket, exactWhenOldWorkIsRetained - underestimate.rollingNanos)
        assertTrue(exactWhenOldWorkIsRetained > 20 * MS)
        assertFalse(underestimate.isRollingBudgetExceeded)
    }

    @Test
    fun aLongCallFillsAtMostOneSecondAndAgesOutDuringIdle() {
        val budget = budget(windowPercent = 100.0)
        val report = spend(budget, 2 * SECOND + 1)

        assertEquals(2 * SECOND + 1, report.elapsedNanos)
        assertEquals(SECOND, report.rollingNanos)
        assertTrue(report.isCallBudgetExceeded)
        assertFalse(report.isRollingBudgetExceeded)

        now += 5 * SECOND
        assertEquals(4 * MS, spend(budget, 4 * MS).rollingNanos)
    }

    @Test
    fun saturatedElapsedTimeDoesNotChangeTheCallVerdict() {
        val budget = budget()
        val limit = Int.MAX_VALUE.toLong()
        val report = spend(budget, limit + 1, limit)

        assertEquals(limit, report.elapsedNanos)
        assertTrue(report.isCallBudgetExceeded)
    }

    @Test
    fun zeroLimitsAllowZeroDurationAndRejectPositiveDuration() {
        val budget = budget(windowPercent = 0.0)
        val zero = spend(budget, 0, 0)
        assertTrue(zero.isMeasured)
        assertEquals(0L, zero.elapsedNanos)
        assertFalse(zero.isCallBudgetExceeded)
        assertFalse(zero.isRollingBudgetExceeded)

        val positive = spend(budget, 1, 0)
        assertTrue(positive.isCallBudgetExceeded)
        assertTrue(positive.isRollingBudgetExceeded)
    }

    @Test
    fun invalidLimitsAreClamped() {
        val belowZero = spend(budget(windowPercent = -1.0), 1, -1)
        assertTrue(belowZero.isCallBudgetExceeded)
        assertTrue(belowZero.isRollingBudgetExceeded)
        assertTrue(spend(budget(windowPercent = Double.NaN), 1).isRollingBudgetExceeded)
        assertFalse(spend(budget(windowPercent = Double.POSITIVE_INFINITY), 2 * SECOND).isRollingBudgetExceeded)
    }

    @Test
    fun offMainCallsRunUnmeasuredAndLeaveTheMainThreadBudgetUnchanged() {
        var clockReads = 0
        var providerCalls = 0
        val budget =
            MainThreadBudget(
                maxWindowPercent = 2.0,
                clock =
                    NanoClock {
                        clockReads++
                        now
                    },
                mainThreadProvider = {
                    providerCalls++
                    Thread.currentThread()
                },
                failOnWrongThread = false,
            )
        assertTrue(spend(budget, 21 * MS).isRollingBudgetExceeded)
        val readsBeforeOffMain = clockReads

        val offMain =
            FutureTask {
                var blockRuns = 0
                val report = budget.measure(0) { blockRuns++ }
                assertEquals(1, blockRuns)
                assertFalse(report.isMeasured)
                assertEquals(0L, report.elapsedNanos)
                assertEquals(0L, report.rollingNanos)
                assertFalse(report.isCallBudgetExceeded)
                assertFalse(report.isRollingBudgetExceeded)
                assertFalse(budget.isRollingBudgetExceeded())
            }
        Thread(offMain).start()
        offMain.get()

        assertEquals(1, providerCalls)
        assertEquals(readsBeforeOffMain, clockReads)
        val next = spend(budget, 1)
        assertEquals(21 * MS + 1, next.rollingNanos)
        assertTrue(next.isRollingBudgetExceeded)
    }

    @Test
    fun strictThreadChecksRejectBothOffMainEntryPoints() {
        val budget =
            MainThreadBudget(
                maxWindowPercent = 2.0,
                clock = NanoClock { throw AssertionError("Unexpected clock read") },
                mainThreadProvider = { Thread() },
                failOnWrongThread = true,
            )

        assertThrows(IllegalStateException::class.java) {
            budget.measure(0) { throw AssertionError("Unexpected block invocation") }
        }
        assertThrows(IllegalStateException::class.java) { budget.isRollingBudgetExceeded() }
    }

    private fun estimateWithOldestHalfOccupied(
        oldestWorkStart: Long,
        newerWork: Long,
    ): MainThreadBudget.Report {
        val budget = budget()
        now = 0
        spend(budget, 0)
        now = oldestWorkStart
        spend(budget, BUCKET / 2)
        now = 2 * BUCKET
        spend(budget, newerWork)
        now = SECOND + BUCKET / 2
        return spend(budget, 0)
    }

    private fun budget(windowPercent: Double = 2.0) =
        MainThreadBudget(
            maxWindowPercent = windowPercent,
            clock = NanoClock { now },
            mainThreadProvider = Thread::currentThread,
        )

    private fun tickingBudget() =
        MainThreadBudget(
            maxWindowPercent = windowPercentForTenNanos(),
            clock =
                NanoClock {
                    val reading = now
                    now += 10
                    reading
                },
            mainThreadProvider = Thread::currentThread,
        )

    private fun windowPercentForTenNanos() = 10.0 / (SECOND / 100.0)

    private fun spend(
        budget: MainThreadBudget,
        nanos: Long,
        limit: Long = REPLAY_LIMIT,
    ): MainThreadBudget.Report = budget.measure(limit) { now += nanos }

    private companion object {
        const val MS = 1_000_000L
        const val SECOND = 1_000 * MS
        const val BUCKET = 15_625_000L
        const val TAP_LIMIT = 500_000L
        const val REPLAY_LIMIT = 4 * MS
    }
}
