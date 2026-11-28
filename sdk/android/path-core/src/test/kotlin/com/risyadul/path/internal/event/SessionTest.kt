package com.risyadul.path.internal.event

import com.risyadul.path.internal.Uuid7
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.Random

class SessionTest {
    private val policy = SessionPolicy(Uuid7(Random(1)))

    @Test
    fun startsASessionOnTheFirstEvent() {
        val session = policy.advance(null, T0)
        assertEquals(T0, session.startedAt)
        assertEquals(T0, session.lastActivityAt)
        assertTrue(session.id.substring(14, 15) == "7")
    }

    @Test
    fun keepsTheSessionWhileEventsArriveWithin30Minutes() {
        var session = policy.advance(null, T0)
        val id = session.id
        repeat(40) { session = policy.advance(session, session.lastActivityAt + IDLE) }
        assertEquals(id, session.id)
        assertEquals(T0 + 40 * IDLE, session.lastActivityAt)
    }

    @Test
    fun rotatesAfterMoreThan30MinutesIdle() {
        val first = policy.advance(null, T0)
        val second = policy.advance(first, T0 + IDLE + 1)
        assertNotEquals(first.id, second.id)
        assertEquals(T0 + IDLE + 1, second.startedAt)
    }

    @Test
    fun rotatesAt24HoursEvenWhenActive() {
        var session = policy.advance(null, T0)
        val id = session.id
        var now = T0
        while (now + MINUTE < T0 + DAY) {
            now += MINUTE
            session = policy.advance(session, now)
        }
        assertEquals(id, session.id)
        session = policy.advance(session, T0 + DAY)
        assertEquals(id, session.id)
        val rotated = policy.advance(session, T0 + DAY + 1)
        assertNotEquals(id, rotated.id)
    }

    @Test
    fun outOfOrderEventsWithinAMinuteBeforeTheStartKeepTheSession() {
        val first = policy.advance(null, T0)
        val early = policy.advance(first, T0 - MINUTE)
        assertEquals(first.id, early.id)
        assertEquals(T0, early.startedAt)
        assertEquals(T0, early.lastActivityAt)
    }

    @Test
    fun rotatesWhenTheClockMovesMoreThanAMinuteBeforeTheSessionStart() {
        val first = policy.advance(null, T0)
        assertNotEquals(first.id, policy.advance(first, T0 - MINUTE - 1).id)
    }

    @Test
    fun aSmallBackwardStepKeepsLastActivityMonotonic() {
        val first = policy.advance(null, T0)
        val later = policy.advance(first, T0 + 10 * MINUTE)
        val back = policy.advance(later, T0 + 5 * MINUTE)
        assertEquals(later.id, back.id)
        assertEquals(T0 + 10 * MINUTE, back.lastActivityAt)
    }

    @Test
    fun screenSequenceCountsScreensAndTracksThePreviousName() {
        val none = ScreenState.NONE
        assertFalse(none.hasScreen)
        assertEquals("", none.name)
        assertEquals(0L, none.seq)
        assertNull(none.previous)

        val home = none.next("Home")
        assertEquals(0L, home.seq)
        assertNull(home.previous)
        val detail = home.next("Detail")
        assertEquals("Detail", detail.name)
        assertEquals(1L, detail.seq)
        assertEquals("Home", detail.previous)
    }

    @Test
    fun aNewSessionRestartsTheSequenceAtTheCurrentScreen() {
        val detail = ScreenState.NONE.next("Home").next("Detail")
        val fresh = detail.forNewSession()
        assertEquals("Detail", fresh.name)
        assertEquals(0L, fresh.seq)
        assertNull(fresh.previous)
        assertEquals(1L, fresh.next("Cart").seq)
        assertFalse(ScreenState.NONE.forNewSession().hasScreen)
    }

    @Test
    fun screenStateRoundTripsThroughItsEncoding() {
        val state = ScreenState.NONE.next("Home\n\"x\"").next("Détail")
        val decoded = ScreenState.decode(state.encode())
        assertEquals(state.name, decoded.name)
        assertEquals(state.seq, decoded.seq)
        assertEquals(state.previous, decoded.previous)
        assertFalse(ScreenState.decode(ScreenState.NONE.encode()).hasScreen)
        assertFalse(ScreenState.decode("garbage").hasScreen)
        assertFalse(ScreenState.decode(null).hasScreen)
    }

    private companion object {
        const val T0 = 1_795_838_880_000L
        const val MINUTE = 60_000L
        const val IDLE = 30 * MINUTE
        const val DAY = 24 * 60 * MINUTE
    }
}
