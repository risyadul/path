package com.risyadul.path.replay.internal.config

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import java.io.File

/** org.json is part of the Android platform, so these run under Robolectric. */
@RunWith(RobolectricTestRunner::class)
class ReplayConfigTest {
    private fun fixture(name: String): String =
        File(checkNotNull(System.getProperty("path.specDir")), "fixtures/valid/$name").readText()

    @Test
    fun `reads the spec replay policy fixture`() {
        val config = checkNotNull(ReplayConfig.parse(fixture("config-response--replay-policy.json")))
        assertTrue(config.isEnabled)
        assertEquals(0.125, config.sampleRate, 0.0)
        assertEquals(5, config.maxFps)
        assertEquals(Quality.HIGH, config.qualityWifi)
        assertEquals(Quality.LOW, config.qualityCellular)
        assertFalse(config.isCellularAllowed)
        assertEquals(2, config.rules.size)
        assertEquals(0, config.rules.fallbackCount)
    }

    @Test
    fun `reads the 200 masking rule fixture`() {
        val config = checkNotNull(ReplayConfig.parse(fixture("config-response--200-masking-rules.json")))
        assertEquals(200, config.rules.size)
    }

    @Test
    fun `tolerant reader falls back to safe defaults`() {
        val config =
            checkNotNull(
                ReplayConfig.parse(
                    """{"replay":{"enabled":"yes","sample_rate":7,"max_fps":60,""" +
                        """"quality_wifi":"ultra","future":1},"extra":{}}""",
                ),
            )
        assertFalse(config.isEnabled)
        assertEquals(1.0, config.sampleRate, 0.0)
        assertEquals(ReplayConfig.MAX_FPS, config.maxFps)
        assertEquals(Quality.LOW, config.qualityWifi)
        assertFalse(config.isCellularAllowed)
        assertTrue(config.rules.isEmpty)
    }

    @Test
    fun `missing replay object means replay off`() {
        val config = checkNotNull(ReplayConfig.parse("""{"kill_switch":true}"""))
        assertFalse(config.isEnabled)
        assertTrue(config.killSwitch)
        assertEquals(0.0, config.sampleRate, 0.0)
    }

    @Test
    fun `non object bodies are rejected`() {
        assertNull(ReplayConfig.parse("[]"))
        assertNull(ReplayConfig.parse("not json"))
        assertNull(ReplayConfig.parse(null))
    }
}
