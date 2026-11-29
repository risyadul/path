package com.risyadul.path.replay.internal

import com.risyadul.path.replay.internal.config.MaskingRules
import com.risyadul.path.replay.internal.config.Quality
import com.risyadul.path.replay.internal.config.ReplayConfig
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ReplayGateTest {
    private fun config(
        enabled: Boolean = true,
        cellular: Boolean = false,
        killSwitch: Boolean = false,
    ) = ReplayConfig(enabled, 1.0, 1, Quality.HIGH, Quality.LOW, cellular, killSwitch, MaskingRules.EMPTY)

    @Suppress("LongParameterList") // One named default per gate input.
    private fun inputs(
        isOptedIn: Boolean = true,
        isRecording: Boolean = true,
        isKilled: Boolean = false,
        config: ReplayConfig = config(),
        isSampled: Boolean = true,
        networkType: String = "wifi",
        isForeground: Boolean = true,
        isOverBudget: Boolean = false,
        isSessionDisabled: Boolean = false,
        hasSession: Boolean = true,
        isSupported: Boolean = true,
    ) = GateInputs(
        isSupported,
        isOptedIn,
        isRecording,
        isKilled,
        config,
        isSampled,
        networkType,
        isForeground,
        isOverBudget,
        isSessionDisabled,
        hasSession,
    )

    @Test
    fun `replay runs when every rule passes`() {
        val verdict = ReplayGate.evaluate(inputs())
        assertTrue(verdict.isActive)
        assertNull(verdict.reason)
        assertEquals(Quality.HIGH, verdict.quality)
    }

    @Test
    fun `each rule can stop replay`() {
        val cases =
            mapOf(
                "no_replay_consent" to inputs(isOptedIn = false),
                "not_recording" to inputs(isRecording = false),
                "killed" to inputs(isKilled = true),
                "killed " to inputs(config = config(killSwitch = true)),
                "disabled_by_config" to inputs(config = config(enabled = false)),
                "not_sampled" to inputs(isSampled = false),
                "network" to inputs(networkType = "cellular"),
                "background" to inputs(isForeground = false),
                "over_budget" to inputs(isOverBudget = true),
                "disk_error" to inputs(isSessionDisabled = true),
                "no_session" to inputs(hasSession = false),
                "unsupported_api" to inputs(isSupported = false),
            )
        cases.forEach { (reason, input) ->
            val verdict = ReplayGate.evaluate(input)
            assertFalse(reason, verdict.isActive)
            assertEquals(reason.trim(), verdict.reason)
        }
    }

    @Test
    fun `cellular needs cellular_allowed and uses cellular quality`() {
        val verdict = ReplayGate.evaluate(inputs(config = config(cellular = true), networkType = "cellular"))
        assertTrue(verdict.isActive)
        assertEquals(Quality.LOW, verdict.quality)
        assertFalse(ReplayGate.evaluate(inputs(config = config(cellular = true), networkType = "none")).isActive)
        assertTrue(ReplayGate.evaluate(inputs(networkType = "ethernet")).isActive)
        assertFalse(ReplayGate.evaluate(inputs(networkType = "vpn")).isActive)
    }

    @Test
    fun `unknown networks never allow replay and other networks count as cellular`() {
        val cellular = config(cellular = true)
        assertFalse(ReplayGate.isNetworkAllowed(cellular, "unknown"))
        assertFalse(ReplayGate.isNetworkAllowed(cellular, "none"))
        assertFalse(ReplayGate.isNetworkAllowed(cellular, ""))
        assertTrue(ReplayGate.isNetworkAllowed(cellular, "other"))
        assertFalse(ReplayGate.isNetworkAllowed(config(), "other"))
        assertFalse(ReplayGate.isUploadAllowed(true, true, false, cellular, "unknown"))
    }

    @Test
    fun `uploads follow consent, recording, kill switch and network`() {
        assertTrue(ReplayGate.isUploadAllowed(true, true, false, config(), "wifi"))
        assertFalse(ReplayGate.isUploadAllowed(false, true, false, config(), "wifi"))
        assertFalse(ReplayGate.isUploadAllowed(true, false, false, config(), "wifi"))
        assertFalse(ReplayGate.isUploadAllowed(true, true, true, config(), "wifi"))
        assertFalse(ReplayGate.isUploadAllowed(true, true, false, config(), "cellular"))
    }
}
