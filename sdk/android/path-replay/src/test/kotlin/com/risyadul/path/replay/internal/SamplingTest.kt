package com.risyadul.path.replay.internal

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class SamplingTest {
    @Test
    fun `sampling is sticky per session id`() {
        val id = "0193a1b2-0000-7000-8000-000000000001"
        val first = Sampling.isSampled(id, 0.5)
        repeat(20) { assertEquals(first, Sampling.isSampled(id, 0.5)) }
        assertEquals(Sampling.fraction(id), Sampling.fraction(String(id.toCharArray())), 0.0)
    }

    @Test
    fun `a session sampled at a rate stays sampled at higher rates`() {
        val ids = List(200) { "session-$it" }
        val atQuarter = ids.filter { Sampling.isSampled(it, 0.25) }
        assertTrue(atQuarter.all { Sampling.isSampled(it, 0.5) })
    }

    @Test
    fun `rates 0 and 1 are exact and fractions are roughly uniform`() {
        val ids = List(4_000) { "0193a1b2-$it" }
        assertFalse(ids.any { Sampling.isSampled(it, 0.0) })
        assertTrue(ids.all { Sampling.isSampled(it, 1.0) })
        val sampled = ids.count { Sampling.isSampled(it, 0.125) }
        assertTrue("sampled $sampled of 4000", sampled in 400..600)
        assertTrue(ids.all { Sampling.fraction(it) in 0.0..1.0 })
    }

    @Test
    fun `fraction matches the documented SHA-256 prefix`() {
        // SHA-256("abc") starts with ba7816bf8f01cfea.
        assertEquals(0xba7816bf8f01cfeaUL.toDouble() / 18446744073709551616.0, Sampling.fraction("abc"), 1e-12)
    }
}
