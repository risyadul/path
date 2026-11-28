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
    fun `a looping animation is accepted after repeated stale frames when nothing moved`() {
        repeat(CaptureGate.MAX_STALE_IN_A_ROW) {
            val snapshot = gate.beginWalk()
            gate.onDraw()
            assertFalse(gate.isFresh(snapshot))
        }
        val snapshot = gate.beginWalk()
        gate.onDraw()
        assertTrue(gate.isFresh(snapshot))
    }

    @Test
    fun `layout or scroll changes never relax the stale check`() {
        repeat(CaptureGate.MAX_STALE_IN_A_ROW + 2) {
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
    fun `self protection disables after three strikes of one kind`() {
        val reasons = mutableListOf<String>()
        val protection = SelfProtection { reasons.add(it) }
        protection.onCaptureOverBudget()
        protection.onCaptureJank()
        protection.onRollingBudgetExceeded()
        protection.onCaptureOverBudget()
        assertFalse(protection.isDisabled)
        protection.onCaptureOverBudget()
        assertTrue(protection.isDisabled)
        protection.onCaptureJank()
        protection.onCaptureJank()
        assertEquals(listOf(SelfProtection.REASON_CAPTURE_BUDGET), reasons)

        protection.reset()
        assertFalse(protection.isDisabled)
    }
}
