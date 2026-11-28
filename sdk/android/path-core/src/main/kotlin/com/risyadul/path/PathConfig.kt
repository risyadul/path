package com.risyadul.path

/**
 * Settings for [Path.init]. Null values from Java callers make the config invalid; [Path.init]
 * then ignores it.
 *
 * @property writeKey the project write key. It is sent as a bearer token and never logged.
 * @property endpoint the collector base URL, for example `https://path.example.com`. Requests go
 *   to `{endpoint}/v1/batch` and `{endpoint}/v1/config`.
 * @property debugLogging logs SDK diagnostics to Logcat. Logs never include properties or keys.
 */
public class PathConfig
    @JvmOverloads
    constructor(
        writeKey: String?,
        endpoint: String?,
        public val debugLogging: Boolean = false,
    ) {
        /** The write key; empty when null was passed, which makes the config invalid. */
        public val writeKey: String = writeKey.orEmpty()

        /** The collector base URL; empty when null was passed, which makes the config invalid. */
        public val endpoint: String = endpoint.orEmpty()

        /** A non-blank write key and an http(s) endpoint with a host. */
        internal val isValid: Boolean
            get() {
                val host = endpoint.trimEnd('/').substringAfter("://", missingDelimiterValue = "")
                val isHttp = endpoint.startsWith("https://") || endpoint.startsWith("http://")
                return writeKey.isNotBlank() && isHttp && host.isNotBlank()
            }

        override fun toString(): String = "PathConfig(endpoint=$endpoint, debugLogging=$debugLogging)"
    }
