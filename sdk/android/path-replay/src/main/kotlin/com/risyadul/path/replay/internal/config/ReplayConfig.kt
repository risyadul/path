package com.risyadul.path.replay.internal.config

import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject

/** Capture size and WebP quality for one `quality_*` tier. */
internal enum class Quality(
    val maxWidthPx: Int,
    val webpQuality: Int,
) {
    LOW(LOW_WIDTH, LOW_Q),
    MEDIUM(MAX_WIDTH, MEDIUM_Q),
    HIGH(MAX_WIDTH, HIGH_Q),
    ;

    companion object {
        /** Unknown or missing values fall back to [LOW] (spec/README.md). */
        fun parse(value: Any?): Quality =
            when (value) {
                "medium" -> MEDIUM
                "high" -> HIGH
                else -> LOW
            }
    }
}

private const val MAX_WIDTH = 360
private const val LOW_WIDTH = 240
private const val LOW_Q = 30
private const val MEDIUM_Q = 40
private const val HIGH_Q = 55

/**
 * The `replay` object and `masking_rules` of `/v1/config`, read tolerantly: unknown fields are
 * ignored and a wrongly typed field takes its safe default (replay off, sample rate 0).
 */
@Suppress("LongParameterList") // Mirrors the config schema.
internal class ReplayConfig(
    val isEnabled: Boolean,
    val sampleRate: Double,
    val maxFps: Int,
    val qualityWifi: Quality,
    val qualityCellular: Quality,
    val isCellularAllowed: Boolean,
    val killSwitch: Boolean,
    val rules: MaskingRules,
) {
    companion object {
        const val DEFAULT_FPS = 5
        const val MAX_FPS = 5

        val DISABLED =
            ReplayConfig(
                isEnabled = false,
                sampleRate = 0.0,
                maxFps = DEFAULT_FPS,
                qualityWifi = Quality.LOW,
                qualityCellular = Quality.LOW,
                isCellularAllowed = false,
                killSwitch = false,
                rules = MaskingRules.EMPTY,
            )

        /** Returns null when [body] is not a JSON object. */
        fun parse(body: String?): ReplayConfig? {
            val root =
                try {
                    body?.let(::JSONObject)
                } catch (_: JSONException) {
                    null
                } ?: return null
            val replay = root.opt("replay") as? JSONObject
            val rate = (replay?.opt("sample_rate") as? Number)?.toDouble()?.takeIf { it.isFinite() } ?: 0.0
            val fps = (replay?.opt("max_fps") as? Number)?.toInt() ?: DEFAULT_FPS
            return ReplayConfig(
                isEnabled = replay?.opt("enabled") == true,
                sampleRate = rate.coerceIn(0.0, 1.0),
                maxFps = fps.coerceIn(1, MAX_FPS),
                qualityWifi = Quality.parse(replay?.opt("quality_wifi")),
                qualityCellular = Quality.parse(replay?.opt("quality_cellular")),
                isCellularAllowed = replay?.opt("cellular_allowed") == true,
                killSwitch = root.opt("kill_switch") == true,
                rules = MaskingRules.parse(root.opt("masking_rules") as? JSONArray),
            )
        }
    }
}
