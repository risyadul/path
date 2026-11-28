package com.risyadul.path.internal.config

import com.risyadul.path.internal.json.JsonFormatException
import com.risyadul.path.internal.json.JsonReader

/**
 * The part of `GET /v1/config` that path-core acts on. Replay and masking fields are kept in the
 * cached raw body for the modules that own them.
 */
internal class RemoteConfig(
    val killSwitch: Boolean,
    val blockedAppVersions: Set<String>,
) {
    /** True when the SDK must stop capturing and uploading for [appVersion]. */
    fun disables(appVersion: String): Boolean = killSwitch || appVersion in blockedAppVersions

    companion object {
        val DEFAULT = RemoteConfig(killSwitch = false, blockedAppVersions = emptySet())

        /**
         * Tolerant reader: unknown fields are ignored and a wrongly typed field falls back to its
         * default. Returns null only when the body is not a JSON object.
         */
        fun parse(body: String?): RemoteConfig? {
            val root =
                try {
                    body?.let { JsonReader.parse(it) } as? Map<*, *>
                } catch (_: JsonFormatException) {
                    null
                } ?: return null
            val blocked =
                (root["blocked_app_versions"] as? List<*>)
                    ?.filterIsInstance<String>()
                    ?.filter { it.isNotEmpty() }
                    ?.toSet()
                    .orEmpty()
            return RemoteConfig(killSwitch = root["kill_switch"] == true, blockedAppVersions = blocked)
        }
    }
}
