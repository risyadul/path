package com.risyadul.path.replay.internal

import com.risyadul.path.replay.internal.config.Quality
import com.risyadul.path.replay.internal.config.ReplayConfig
import java.security.MessageDigest

/**
 * Sticky per-session sampling: a session is sampled when the first 8 bytes of SHA-256(session_id),
 * read as an unsigned fraction of 2^64, are below `sample_rate`. The same session id always gets
 * the same answer on every device, SDK and process.
 */
internal object Sampling {
    private const val BYTES = 8
    private const val BYTE_MASK = 0xFFL
    private const val BITS = 8
    private const val TWO_POW_64 = 18446744073709551616.0

    fun fraction(sessionId: String): Double {
        val digest = MessageDigest.getInstance("SHA-256").digest(sessionId.toByteArray(Charsets.UTF_8))
        var value = 0L
        for (i in 0 until BYTES) value = (value shl BITS) or (digest[i].toLong() and BYTE_MASK)
        val unsigned = if (value >= 0) value.toDouble() else value.toDouble() + TWO_POW_64
        return unsigned / TWO_POW_64
    }

    fun isSampled(
        sessionId: String,
        sampleRate: Double,
    ): Boolean =
        when {
            sampleRate <= 0.0 -> false
            sampleRate >= 1.0 -> true
            else -> fraction(sessionId) < sampleRate
        }
}

/** Everything replay activation depends on, read on the replay thread. */
@Suppress("LongParameterList") // One flag per activation rule.
internal class GateInputs(
    val isSupported: Boolean,
    val isOptedIn: Boolean,
    val isRecording: Boolean,
    val isKilled: Boolean,
    val config: ReplayConfig,
    val isSampled: Boolean,
    val networkType: String,
    val isForeground: Boolean,
    val isSessionDisabled: Boolean,
    val hasSession: Boolean,
)

internal class GateVerdict(
    val isActive: Boolean,
    val quality: Quality,
    /** Why replay is off (for logs), or null when active. */
    val reason: String?,
)

/** Replay runs only when every rule passes (docs/PLAN.md §12). */
internal object ReplayGate {
    fun isUploadAllowed(
        isOptedIn: Boolean,
        isRecording: Boolean,
        isKilled: Boolean,
        config: ReplayConfig,
        networkType: String,
    ): Boolean = isOptedIn && isRecording && !isKilled && !config.killSwitch && isNetworkAllowed(config, networkType)

    fun isNetworkAllowed(
        config: ReplayConfig,
        networkType: String,
    ): Boolean = isUnmetered(networkType) || (config.isCellularAllowed && networkType != NONE)

    fun evaluate(inputs: GateInputs): GateVerdict {
        val config = inputs.config
        val reason =
            when {
                !inputs.isSupported -> "unsupported_api"
                inputs.isKilled || config.killSwitch -> "killed"
                !inputs.isOptedIn -> "no_replay_consent"
                !inputs.isRecording -> "not_recording"
                !config.isEnabled -> "disabled_by_config"
                !inputs.hasSession -> "no_session"
                !inputs.isSampled -> "not_sampled"
                inputs.isSessionDisabled -> "self_disabled"
                !isNetworkAllowed(config, inputs.networkType) -> "network"
                !inputs.isForeground -> "background"
                else -> null
            }
        val quality = if (isUnmetered(inputs.networkType)) config.qualityWifi else config.qualityCellular
        return GateVerdict(reason == null, quality, reason)
    }

    private fun isUnmetered(networkType: String): Boolean = networkType == "wifi" || networkType == "ethernet"

    private const val NONE = "none"
}
