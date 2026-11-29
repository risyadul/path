package com.risyadul.path.replay.internal.net

import androidx.annotation.WorkerThread
import com.risyadul.path.replay.internal.ReplayStats
import com.risyadul.path.replay.internal.store.ReplayQueue
import java.io.IOException
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URL
import java.util.Random

internal class ReplayResponse(
    val code: Int,
    val retryAfter: String?,
)

internal fun interface ReplayTransport {
    /** POSTs [body] to [url]; throws [IOException] for connection or protocol failures. */
    @Throws(IOException::class)
    fun post(
        url: String,
        headers: Map<String, String>,
        body: ByteArray,
    ): ReplayResponse
}

/** [ReplayTransport] over HttpURLConnection. Upload thread only. */
internal class UrlConnectionReplayTransport : ReplayTransport {
    override fun post(
        url: String,
        headers: Map<String, String>,
        body: ByteArray,
    ): ReplayResponse {
        val connection = URL(url).openConnection() as? HttpURLConnection ?: throw IOException("Not an HTTP URL")
        try {
            connection.requestMethod = "POST"
            connection.connectTimeout = CONNECT_TIMEOUT_MILLIS
            connection.readTimeout = READ_TIMEOUT_MILLIS
            connection.instanceFollowRedirects = false
            connection.useCaches = false
            connection.doOutput = true
            headers.forEach { (name, value) -> connection.setRequestProperty(name, value) }
            connection.setFixedLengthStreamingMode(body.size)
            connection.outputStream.use { it.write(body) }
            val code = connection.responseCode
            val stream =
                if (code >= HTTP_ERROR) connection.errorStream else runCatching { connection.inputStream }.getOrNull()
            stream?.use { input -> drain(input) }
            return ReplayResponse(code, connection.getHeaderField("Retry-After"))
        } finally {
            connection.disconnect()
        }
    }

    private fun drain(input: InputStream) {
        val buffer = ByteArray(DRAIN_BYTES)
        var total = 0
        while (total < MAX_RESPONSE_BYTES) {
            val read = input.read(buffer)
            if (read < 0) break
            total += read
        }
    }

    private companion object {
        const val CONNECT_TIMEOUT_MILLIS = 10_000
        const val READ_TIMEOUT_MILLIS = 20_000
        const val HTTP_ERROR = 400
        const val DRAIN_BYTES = 4 * 1024
        const val MAX_RESPONSE_BYTES = 64 * 1024
    }
}

internal class ReplayTarget(
    val endpoint: String,
    val writeKey: String,
    val userAgent: String,
)

/**
 * Sends queued chunks oldest first to `POST {endpoint}/v1/replay` with path-core's rules:
 * 2xx deletes; 401/403/404/407 pause uploads for the rest of the process and keep the files;
 * 408/429/5xx and network failures keep the file and back off (full jitter 1 s → 30 s, honouring
 * Retry-After); any other 4xx (a payload the server will never take) drops the chunk.
 * Resending a chunk replaces it server-side, so retries are idempotent. Upload thread only.
 */
@WorkerThread
internal class ReplayUploader(
    private val queue: ReplayQueue,
    private val transport: ReplayTransport,
    private val target: () -> ReplayTarget?,
    private val stats: ReplayStats,
    private val clock: () -> Long = System::currentTimeMillis,
    private val random: Random = Random(),
) {
    private var attempt = 0
    private var nextAttemptAt = 0L

    @Volatile
    var isPaused: Boolean = false
        private set

    /**
     * Uploads until the queue is empty, [isAllowed] turns false or a chunk fails. Returns the delay
     * before the next attempt, or null when there is nothing to retry.
     */
    @Suppress("ReturnCount") // Each stop condition returns its own retry delay.
    fun flush(isAllowed: () -> Boolean): Long? {
        repeat(MAX_CHUNKS_PER_FLUSH) {
            if (isPaused || !isAllowed()) return null
            val now = clock()
            if (now < nextAttemptAt) return nextAttemptAt - now
            val destination = target() ?: return null
            val chunk = queue.oldest() ?: return null
            val body =
                try {
                    chunk.read()
                } catch (_: IOException) {
                    queue.remove(chunk)
                    return@repeat
                }
            // Consent may have been withdrawn while the chunk was read: never send it then.
            if (isPaused || !isAllowed()) return null
            val delay = send(destination, body)
            when (delay) {
                SENT_OK -> {
                    queue.remove(chunk)
                    stats.chunksUploaded.incrementAndGet()
                    attempt = 0
                }
                DROP -> {
                    queue.remove(chunk)
                    stats.chunksRejected.incrementAndGet()
                    attempt = 0
                }
                PAUSE -> {
                    isPaused = true
                    return null
                }
                else -> {
                    attempt++
                    nextAttemptAt = now + delay
                    return delay
                }
            }
        }
        return 0L
    }

    private fun send(
        destination: ReplayTarget,
        body: ByteArray,
    ): Long {
        val headers =
            mapOf(
                "Authorization" to "Bearer ${destination.writeKey}",
                "Content-Type" to "application/x-protobuf",
                "Content-Encoding" to "gzip",
                "User-Agent" to destination.userAgent,
            )
        val response =
            try {
                transport.post("${destination.endpoint}/v1/replay", headers, body)
            } catch (_: IOException) {
                return backoff(null)
            }
        val code = response.code
        return when {
            code in HTTP_OK -> SENT_OK
            code in AUTH_ERRORS -> PAUSE
            code == HTTP_TIMEOUT || code == HTTP_TOO_MANY || code in HTTP_SERVER ->
                backoff(parseRetryAfter(response.retryAfter))
            code in HTTP_CLIENT -> DROP
            else -> backoff(null)
        }
    }

    private fun backoff(retryAfterMillis: Long?): Long {
        val ceiling = minOf(MAX_BACKOFF_MILLIS, BASE_BACKOFF_MILLIS shl attempt.coerceIn(0, MAX_SHIFT))
        val jittered = (random.nextDouble() * (ceiling + 1)).toLong().coerceIn(1L, ceiling)
        return maxOf(jittered, retryAfterMillis ?: 0L)
    }

    companion object {
        private const val SENT_OK = -1L
        private const val DROP = -2L
        private const val PAUSE = -3L
        private const val MAX_CHUNKS_PER_FLUSH = 50
        private const val BASE_BACKOFF_MILLIS = 1_000L
        private const val MAX_BACKOFF_MILLIS = 30_000L
        private const val MAX_RETRY_AFTER_MILLIS = 30 * 60 * 1000L
        private const val MAX_SHIFT = 20
        private const val MILLIS_PER_SECOND = 1_000L
        private const val HTTP_TIMEOUT = 408
        private const val HTTP_TOO_MANY = 429
        private val HTTP_OK = 200..299
        private val HTTP_CLIENT = 400..499
        private val HTTP_SERVER = 500..599
        private val AUTH_ERRORS = setOf(401, 403, 404, 407)

        /** Delta-seconds only; HTTP dates fall back to the jittered backoff. */
        internal fun parseRetryAfter(value: String?): Long? {
            val seconds = value?.trim()?.toLongOrNull() ?: return null
            if (seconds < 0) return null
            return minOf(seconds, MAX_RETRY_AFTER_MILLIS / MILLIS_PER_SECOND) * MILLIS_PER_SECOND
        }
    }
}
