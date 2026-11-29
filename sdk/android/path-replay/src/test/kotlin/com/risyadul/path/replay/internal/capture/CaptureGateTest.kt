package com.risyadul.path.replay.internal.capture

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class CaptureGateTest {
    private val gate = CaptureGate().apply { minIntervalMillis = 1_000L }

    @Test
    fun `nothing is armed until a draw marks the window dirty`() {
        assertFalse(gate.shouldArm(10_000L))
        gate.onDraw()
        assertTrue(gate.shouldArm(10_000L))
    }

    @Test
    fun `only one capture is in flight`() {
        gate.onDraw()
        assertTrue(gate.shouldArm(10_000L))
        assertFalse(gate.shouldArm(10_000L))
    }

    @Test
    fun `captures respect max fps`() {
        gate.onDraw()
        assertTrue(gate.shouldArm(10_000L))
        assertEquals(CaptureGate.IdleDecision.CAPTURE, gate.onIdle(isLastFrameSlow = false, isBudgetSpent = false))
        val snapshot = gate.beginWalk()
        assertTrue(gate.isFresh(snapshot))
        gate.finish(10_000L)

        gate.onDraw()
        assertFalse(gate.shouldArm(10_500L))
        assertTrue(gate.shouldArm(11_000L))
    }

    @Test
    fun `slow frames and a spent budget skip without capturing and release the slot`() {
        gate.onDraw()
        assertTrue(gate.shouldArm(10_000L))
        val slow = gate.onIdle(isLastFrameSlow = true, isBudgetSpent = false)
        assertEquals(CaptureGate.IdleDecision.SKIP_SLOW_FRAME, slow)
        assertFalse(gate.isInFlight)
        assertTrue(gate.isDirty)

        assertTrue(gate.shouldArm(10_000L))
        assertEquals(CaptureGate.IdleDecision.SKIP_BUDGET, gate.onIdle(isLastFrameSlow = false, isBudgetSpent = true))
        assertTrue(gate.isDirty)
    }

    @Test
    fun `a clean window is not captured`() {
        gate.onDraw()
        assertTrue(gate.shouldArm(10_000L))
        gate.beginWalk()
        assertEquals(CaptureGate.IdleDecision.SKIP_CLEAN, gate.onIdle(isLastFrameSlow = false, isBudgetSpent = false))
    }

    @Test
    fun `a draw between walk and copy makes the frame stale and keeps the window dirty`() {
        gate.onDraw()
        val snapshot = gate.beginWalk()
        assertFalse(gate.isDirty)
        gate.onDraw()
        assertFalse(gate.isFresh(snapshot))
        assertTrue(gate.isDirty)
    }

    @Test
    fun `stale frames are always dropped, even during a looping animation`() {
        repeat(10) {
            val snapshot = gate.beginWalk()
            gate.onDraw()
            assertFalse(gate.isFresh(snapshot))
        }
    }

    @Test
    fun `layout or scroll changes make a frame stale`() {
        repeat(5) {
            val snapshot = gate.beginWalk()
            gate.onGeometryChanged()
            assertFalse(gate.isFresh(snapshot))
        }
    }

    @Test
    fun `an abandoned capture stays dirty`() {
        gate.onDraw()
        assertTrue(gate.shouldArm(10_000L))
        gate.beginWalk()
        gate.abandon(10_000L)
        assertTrue(gate.isDirty)
        assertFalse(gate.isInFlight)
    }

    @Test
    fun `self protection disables after three strikes of one kind within a minute`() {
        val reasons = mutableListOf<String>()
        var now = 0L
        val protection = SelfProtection({ reasons.add(it) }) { now }
        protection.onCaptureOverBudget()
        protection.onRollingBudgetExceeded()
        protection.onCaptureOverBudget()
        assertFalse(protection.isDisabled)
        now += 59_000L
        protection.onCaptureOverBudget()
        assertTrue(protection.isDisabled)
        protection.onRollingBudgetExceeded()
        protection.onRollingBudgetExceeded()
        assertEquals(listOf(SelfProtection.REASON_CAPTURE_BUDGET), reasons)
    }

    @Test
    fun `strikes older than a minute are forgotten`() {
        var now = 0L
        val protection = SelfProtection({}) { now }
        protection.onCaptureOverBudget()
        protection.onCaptureOverBudget()
        now += SelfProtection.STRIKE_WINDOW_MILLIS
        protection.onCaptureOverBudget()
        assertFalse(protection.isDisabled)
        now += 1_000L
        protection.onCaptureOverBudget()
        assertFalse(protection.isDisabled)
        protection.onCaptureOverBudget()
        assertTrue(protection.isDisabled)
    }
}
