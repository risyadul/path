package com.risyadul.path.internal.config

import com.risyadul.path.internal.PathLog
import com.risyadul.path.internal.capture.ReplayBridge
import com.risyadul.path.internal.net.HttpRequest
import com.risyadul.path.internal.net.HttpTransport
import com.risyadul.path.internal.net.UploadTarget
import com.risyadul.path.internal.store.PathDatabase
import java.io.IOException
import java.net.URLEncoder
import java.security.MessageDigest

/**
 * Fetches `GET {endpoint}/v1/config` with an ETag cache keyed by project (write key hash),
 * endpoint, app version, SDK name and SDK version. Runs on the upload thread.
 */
internal class ConfigFetcher(
    private val database: PathDatabase,
    private val transport: HttpTransport,
    private val target: UploadTarget,
    private val appVersion: String,
    private val sdkName: String,
    private val sdkVersion: String,
) {
    private val cacheKey: String by lazy {
        val raw = listOf(target.endpoint, target.writeKey, appVersion, sdkName, sdkVersion).joinToString("\u0000")
        MessageDigest
            .getInstance("SHA-256")
            .digest(raw.toByteArray(Charsets.UTF_8))
            .joinToString("") { "%02x".format(it) }
    }

    /** The cached configuration for this exact key, or null when none is stored. */
    fun cached(): RemoteConfig? {
        if (database.kvGet(KEY_CACHE_KEY) != cacheKey) return null
        val body = database.kvGet(KEY_BODY)
        return RemoteConfig.parse(body)?.also { ReplayBridge.publishConfig(body) }
    }

    /** Returns the current configuration, or null when the server could not be read. */
    fun fetch(): RemoteConfig? {
        val etag = if (database.kvGet(KEY_CACHE_KEY) == cacheKey) database.kvGet(KEY_ETAG) else null
        val headers = LinkedHashMap<String, String>()
        headers["Authorization"] = "Bearer ${target.writeKey}"
        headers["Accept"] = "application/json"
        headers["User-Agent"] = target.userAgent
        if (etag != null) headers["If-None-Match"] = etag
        val response =
            try {
                transport.execute(HttpRequest("GET", url(), headers))
            } catch (failure: IOException) {
                PathLog.debug("Config fetch failed: ${failure.javaClass.simpleName}")
                null
            } ?: return null
        PathLog.debug("Config fetch: HTTP ${response.code}")
        return when (response.code) {
            HTTP_OK ->
                RemoteConfig.parse(response.body)?.also {
                    ReplayBridge.publishConfig(response.body)
                    database.kvPut(
                        mapOf(
                            KEY_CACHE_KEY to cacheKey,
                            KEY_ETAG to response.header("ETag"),
                            KEY_BODY to response.body,
                        ),
                    )
                }
            HTTP_NOT_MODIFIED -> cached()
            else -> null
        }
    }

    private fun url(): String =
        "${target.endpoint}/v1/config?app_version=${encode(appVersion)}" +
            "&sdk_name=${encode(sdkName)}&sdk_version=${encode(sdkVersion)}"

    private fun encode(value: String): String = URLEncoder.encode(value, "UTF-8")

    companion object {
        const val KEY_CACHE_KEY = "config.key"
        const val KEY_ETAG = "config.etag"
        const val KEY_BODY = "config.body"
        private const val HTTP_OK = 200
        private const val HTTP_NOT_MODIFIED = 304
    }
}
