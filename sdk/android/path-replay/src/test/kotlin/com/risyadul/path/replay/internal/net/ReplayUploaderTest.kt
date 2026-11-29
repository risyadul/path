package com.risyadul.path.replay.internal.net

import com.risyadul.path.replay.internal.ReplayStats
import com.risyadul.path.replay.internal.store.ReplayQueue
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.IOException
import java.util.Random

class ReplayUploaderTest {
    @get:Rule
    val folder = TemporaryFolder()

    private class Call(
        val url: String,
        val headers: Map<String, String>,
        val body: ByteArray,
    )

    private val calls = ArrayList<Call>()
    private val responses = ArrayDeque<() -> ReplayResponse>()
    private val transport =
        ReplayTransport { url, headers, body ->
            calls.add(Call(url, headers, body))
            responses.removeFirst().invoke()
        }
    private val stats = ReplayStats()
    private var now = 1_000_000L
    private val queue by lazy { ReplayQueue(folder.newFolder()) }
    private val uploader by lazy {
        val target = ReplayTarget("https://path.test", "wk_secret", "path-android/0.1.0")
        ReplayUploader(queue, transport, { target }, stats, { now }, Random(1))
    }

    private fun respond(
        code: Int,
        retryAfter: String? = null,
    ) {
        responses.addLast { ReplayResponse(code, retryAfter) }
    }

    @Test
    fun `a chunk already read is not sent once consent is withdrawn`() {
        queue.enqueue(byteArrayOf(1, 2))
        var checks = 0
        // Allowed at the top of the loop, withdrawn while the chunk is being read.
        assertNull(uploader.flush { checks++ == 0 })
        assertTrue(calls.isEmpty())
        assertTrue(checks >= 2)
    }

    @Test
    fun `accepted chunks are deleted and sent with the replay headers`() {
        queue.enqueue(byteArrayOf(1, 2))
        queue.enqueue(byteArrayOf(3))
        respond(202)
        respond(200)
        assertNull(uploader.flush { true })
        assertEquals(0, queue.size())
        assertEquals(2, calls.size)
        val call = calls.first()
        assertEquals("https://path.test/v1/replay", call.url)
        assertEquals("Bearer wk_secret", call.headers["Authorization"])
        assertEquals("application/x-protobuf", call.headers["Content-Type"])
        assertEquals("gzip", call.headers["Content-Encoding"])
        assertArrayEquals(byteArrayOf(1, 2), call.body)
        assertEquals(2L, stats.chunksUploaded.get())
    }

    @Test
    fun `auth errors pause uploads and keep the chunk`() {
        for (code in listOf(401, 403, 404, 407)) {
            val queue = ReplayQueue(folder.newFolder())
            queue.enqueue(byteArrayOf(1))
            val uploader = ReplayUploader(queue, transport, { ReplayTarget("https://p", "k", "ua") }, stats, { now })
            respond(code)
            assertNull(uploader.flush { true })
            assertTrue(uploader.isPaused)
            assertEquals(1, queue.size())
            val before = calls.size
            assertNull(uploader.flush { true })
            assertEquals(before, calls.size)
        }
    }

    @Test
    fun `payload errors drop the chunk and continue`() {
        queue.enqueue(byteArrayOf(1))
        queue.enqueue(byteArrayOf(2))
        respond(400)
        respond(413)
        assertNull(uploader.flush { true })
        assertEquals(0, queue.size())
        assertEquals(2L, stats.chunksRejected.get())
    }

    @Test
    fun `retryable responses back off with jitter and honour Retry-After`() {
        queue.enqueue(byteArrayOf(1))
        respond(503)
        val first = checkNotNull(uploader.flush { true })
        assertTrue(first in 1L..1_000L)
        assertEquals(1, queue.size())

        // Still inside the backoff window: nothing is sent.
        assertEquals(first, uploader.flush { true })
        assertEquals(1, calls.size)

        now += first
        respond(429, retryAfter = "120")
        assertEquals(120_000L, uploader.flush { true })

        now += 120_000L
        respond(408)
        val third = checkNotNull(uploader.flush { true })
        assertTrue(third in 1L..4_000L)

        now += third
        responses.addLast { throw IOException("offline") }
        assertTrue(checkNotNull(uploader.flush { true }) in 1L..8_000L)

        now += 60_000L
        respond(200)
        assertNull(uploader.flush { true })
        assertEquals(0, queue.size())
    }

    @Test
    fun `nothing is sent while uploads are not allowed`() {
        queue.enqueue(byteArrayOf(1))
        assertNull(uploader.flush { false })
        assertEquals(0, calls.size)
    }

    @Test
    fun `retry after parsing`() {
        assertEquals(5_000L, ReplayUploader.parseRetryAfter(" 5 "))
        assertNull(ReplayUploader.parseRetryAfter("-1"))
        assertNull(ReplayUploader.parseRetryAfter("Wed, 21 Oct 2026 07:28:00 GMT"))
        assertEquals(30 * 60 * 1000L, ReplayUploader.parseRetryAfter("999999"))
    }
}
