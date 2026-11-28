package com.risyadul.path

/**
 * Settings for [Path.init].
 *
 * @property writeKey the project write key. It is sent as a bearer token and never logged.
 * @property endpoint the collector base URL, for example `https://path.example.com`. Requests go
 *   to `{endpoint}/v1/batch` and `{endpoint}/v1/config`.
 * @property debugLogging logs SDK diagnostics to Logcat. Logs never include properties or keys.
 */
public class PathConfig
    @JvmOverloads
    constructor(
        public val writeKey: String,
        public val endpoint: String,
        public val debugLogging: Boolean = false,
    ) {
        /** A non-blank write key and an http(s) endpoint with a host. */
        internal val isValid: Boolean
            get() {
                val host = endpoint.trimEnd('/').substringAfter("://", missingDelimiterValue = "")
                val isHttp = endpoint.startsWith("https://") || endpoint.startsWith("http://")
                return writeKey.isNotBlank() && isHttp && host.isNotBlank()
            }

        override fun toString(): String = "PathConfig(endpoint=$endpoint, debugLogging=$debugLogging)"
    }
