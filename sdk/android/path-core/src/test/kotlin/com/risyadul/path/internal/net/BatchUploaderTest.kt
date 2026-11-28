package com.risyadul.path.internal.net

import com.risyadul.path.internal.Uuid7
import com.risyadul.path.internal.store.EventStore
import com.risyadul.path.internal.store.PathDatabase
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import java.io.IOException
import java.util.Random

@RunWith(RobolectricTestRunner::class)
class BatchUploaderTest {
    private val database = PathDatabase(RuntimeEnvironment.getApplication())
    private val store = EventStore(database)
    private val transport = FakeTransport()
    private var now = T0
    private var jitter = 0.5
    private val random =
        object : Random() {
            override fun nextDouble(): Double = jitter
        }
    private val target = UploadTarget("https://collector.example", "wk_test", "path-android/test")

    @After
    fun close() {
        database.close()
    }

    @Test
    fun postsAGzippedEnvelopeWithTheWriteKey() {
        append(2)
        transport.replyStatuses("accepted", "accepted")

        assertNull(uploader().flush { true })

        val request = transport.requests.single()
        assertEquals("POST", request.method)
        assertEquals("https://collector.example/v1/batch", request.url)
        assertEquals("Bearer wk_test", request.headers["Authorization"])
        assertEquals("gzip", request.headers["Content-Encoding"])
        assertEquals("application/json", request.headers["Content-Type"])
        val envelope = FakeTransport.envelope(request)
        assertEquals(1L, envelope["schema_version"])
        assertEquals(listOf(0L, 1L), FakeTransport.events(request).map { it["i"] })
        assertEquals(0L, store.count())
    }

    @Test
    fun acceptedAndDropResultsDeleteRowsAndPartialRetryBacksOff() {
        append(3)
        transport.replyStatuses("accepted", "retry", "drop")
        transport.replyStatuses("accepted")

        val uploader = uploader()
        assertEquals(500L, uploader.flush { true })
        assertEquals(1, transport.requests.size)
        assertEquals(1L, store.count())
        assertEquals(1L, uploader.droppedByServer.get())

        now += 500
        assertNull(uploader.flush { true })
        assertEquals(listOf(1L), FakeTransport.events(transport.requests[1]).map { it["i"] })
        assertEquals(batchId(0), batchId(1))
        assertEquals(0L, store.count())
    }

    @Test
    fun aRetryResendsExactlyTheInflightRowsWhenNewRowsArrive() {
        append(2)
        transport.reply(503)
        val uploader = uploader()
        now += checkNotNull(uploader.flush { true })

        append(3)
        transport.replyStatuses("accepted", "accepted")
        transport.replyStatuses("accepted", "accepted", "accepted")
        assertNull(uploader.flush { true })

        assertEquals(listOf(0L, 1L), FakeTransport.events(transport.requests[1]).map { it["i"] })
        assertEquals(batchId(0), batchId(1))
        assertEquals(listOf(2L, 3L, 4L), FakeTransport.events(transport.requests[2]).map { it["i"] })
        assertNotEquals(batchId(1), batchId(2))
    }

    @Test
    fun inflightRowsRemovedLocallyAreNotResentUnderTheOldBatchId() {
        append(2)
        transport.reply(503)
        val uploader = uploader()
        now += checkNotNull(uploader.flush { true })

        store.clear()
        append(1)
        transport.replyStatuses("accepted")
        assertNull(uploader.flush { true })

        assertNotEquals(batchId(0), batchId(1))
    }

    @Test
    fun authAndRoutingErrorsPauseUploadsAndKeepTheRows() {
        for (code in listOf(401, 403, 404, 407)) {
            store.clear()
            transport.requests.clear()
            append(2)
            transport.reply(code, """{"code":"unauthorized","message":"no"}""")
            val uploader = uploader()

            assertNull(uploader.flush { true })
            assertNull(uploader.flush { true })
            assertEquals(1, transport.requests.size)
            assertEquals(2L, store.count())
            assertTrue(uploader.isPaused)

            uploader.resume()
            transport.replyStatuses("accepted", "accepted")
            assertNull(uploader.flush { true })
            assertEquals(batchId(0), batchId(1))
            assertEquals(0L, store.count())
            assertEquals(0L, uploader.droppedByRejection.get())
        }
    }

    @Test
    fun aPauseLastsOnlyForTheProcess() {
        append(1)
        transport.reply(401)
        uploader().flush { true }

        transport.replyStatuses("accepted")
        assertNull(uploader().flush { true })
        assertEquals(0L, store.count())
    }

    @Test
    fun resetClearsInflightStateAndBackoff() {
        append(2)
        transport.reply(503)
        val uploader = uploader()
        uploader.flush { true }

        uploader.reset()
        append(1)
        transport.replyStatuses("accepted", "accepted", "accepted")
        assertNull(uploader.flush { true })
        assertNotEquals(batchId(0), batchId(1))
    }

    @Test
    fun resultsAreMatchedByIndexAndMissingResultsAreKept() {
        append(3)
        transport.reply(
            200,
            """{"results":[{"index":2,"status":"accepted","event_id":"x"},{"index":0,"status":"accepted"},""" +
                """{"index":9,"status":"accepted"},{"index":1,"status":"maybe"}],"extra":true}""",
        )
        transport.replyStatuses("accepted")
        val uploader = uploader()

        now += checkNotNull(uploader.flush { true })
        assertNull(uploader.flush { true })

        assertEquals(listOf(1L), FakeTransport.events(transport.requests[1]).map { it["i"] })
    }

    @Test
    fun allRetryResultsBackOffAndResendTheSameBatchId() {
        append(2)
        transport.replyStatuses("retry", "retry")
        transport.replyStatuses("accepted", "accepted")
        val uploader = uploader()

        val delay = uploader.flush { true }
        assertEquals(500L, delay)
        assertEquals(2L, store.count())
        assertEquals(500L, uploader.flush { true })
        assertEquals(1, transport.requests.size)

        now += 500
        assertNull(uploader.flush { true })
        assertEquals(batchId(0), batchId(1))
    }

    @Test
    fun networkFailuresKeepRowsAndBackOffExponentially() {
        append(1)
        jitter = 0.999_999
        repeat(6) { transport.failWith(IOException("offline")) }
        val uploader = uploader()

        val delays =
            (0 until 6).map {
                val delay = checkNotNull(uploader.flush { true })
                now += delay
                delay
            }

        assertEquals(listOf(1_000L, 2_000L, 4_000L, 8_000L, 16_000L, 30_000L), delays)
        assertEquals(1L, store.count())
        assertEquals(
            1,
            transport.requests
                .map { batchIdOf(it) }
                .distinct()
                .size,
        )
    }

    @Test
    fun serverErrorsAndTimeoutsAreRetried() {
        append(1)
        for (code in listOf(408, 500, 502, 503, 504)) transport.reply(code)
        transport.replyStatuses("accepted")
        val uploader = uploader()
        repeat(5) {
            now += checkNotNull(uploader.flush { true })
            assertEquals(1L, store.count())
        }
        assertNull(uploader.flush { true })
        assertEquals(0L, store.count())
    }

    @Test
    fun tooManyRequestsHonoursRetryAfter() {
        append(1)
        transport.reply(429, """{"code":"rate_limited","message":"slow down"}""", mapOf("Retry-After" to "20"))
        val uploader = uploader()

        assertEquals(20_000L, uploader.flush { true })
        now += 19_999
        assertEquals(1L, uploader.flush { true })
        assertEquals(1, transport.requests.size)
        assertEquals(1L, store.count())
    }

    @Test
    fun aRegainedNetworkSkipsOnlyNetworkBackoff() {
        append(1)
        transport.failWith(IOException("offline"))
        transport.reply(429, null, mapOf("Retry-After" to "60"))
        val uploader = uploader()

        uploader.flush { true }
        uploader.onNetworkAvailable()
        assertEquals(60_000L, uploader.flush { true })
        uploader.onNetworkAvailable()
        assertEquals(60_000L, uploader.flush { true })
        assertEquals(2, transport.requests.size)
    }

    @Test
    fun payloadTooLargeHalvesTheBatchWithANewBatchId() {
        append(8)
        transport.reply(413, """{"code":"batch_too_large","message":"too big"}""")
        transport.replyStatuses("accepted", "accepted", "accepted", "accepted")
        transport.replyStatuses("accepted", "accepted", "accepted", "accepted")
        val uploader = uploader(UploadSettings(maxBatchEvents = 8))

        assertNull(uploader.flush { true })

        assertEquals(listOf(8, 4, 4), transport.requests.map { FakeTransport.events(it).size })
        assertNotEquals(batchId(0), batchId(1))
        assertEquals(0L, store.count())
        assertEquals(8, uploader.batchLimit)
    }

    @Test
    fun theBatchLimitStaysReducedUntilTheQueueDrains() {
        append(8)
        transport.reply(413)
        transport.replyStatuses("accepted", "accepted", "accepted", "accepted")
        transport.reply(503)
        val uploader = uploader(UploadSettings(maxBatchEvents = 8))

        now += checkNotNull(uploader.flush { true })
        assertEquals(4, uploader.batchLimit)

        transport.replyStatuses("accepted", "accepted", "accepted", "accepted")
        append(6)
        transport.replyStatuses("accepted", "accepted", "accepted", "accepted")
        transport.replyStatuses("accepted", "accepted")
        assertNull(uploader.flush { true })
        assertEquals(listOf(8, 4, 4, 4, 4, 2), transport.requests.map { FakeTransport.events(it).size })
        assertEquals(8, uploader.batchLimit)
    }

    @Test
    fun aSingleEventThatIsTooLargeIsDropped() {
        append(2)
        transport.reply(413)
        transport.replyStatuses("accepted")
        val uploader = uploader(UploadSettings(maxBatchEvents = 1))

        assertNull(uploader.flush { true })

        assertEquals(1L, uploader.droppedByRejection.get())
        assertEquals(listOf(1L), FakeTransport.events(transport.requests[1]).map { it["i"] })
    }

    @Test
    fun payloadErrorsDropTheBatchAndCountIt() {
        val uploader = uploader()
        for (code in listOf(400, 411, 415, 422)) {
            append(3)
            transport.reply(code, """{"code":"malformed_envelope","message":"bad"}""")
            assertNull(uploader.flush { true })
            assertEquals(0L, store.count())
        }
        assertEquals(12L, uploader.droppedByRejection.get())
        assertEquals(
            4,
            transport.requests
                .map(::batchIdOf)
                .distinct()
                .size,
        )
    }

    @Test
    fun anUnreadableSuccessBodyKeepsRowsAndBacksOff() {
        append(1)
        transport.reply(200, "<html>captive portal</html>")
        assertEquals(500L, uploader().flush { true })
        assertEquals(1L, store.count())
    }

    @Test
    fun batchesStopAtTheByteLimit() {
        append(5, size = 1_000)
        repeat(3) { transport.reply(200, null) }
        val uploader = uploader(UploadSettings(maxBatchBytes = 2_500))

        uploader.flush { true }

        assertEquals(2, FakeTransport.events(transport.requests[0]).size)
    }

    @Test
    fun theInflightBatchSurvivesAProcessRestart() {
        append(2)
        transport.reply(503)
        uploader().flush { true }

        append(2)
        transport.replyStatuses("accepted", "accepted")
        transport.replyStatuses("accepted", "accepted")
        now += 60_000
        assertNull(uploader().flush { true })

        assertEquals(listOf(0L, 1L), FakeTransport.events(transport.requests[1]).map { it["i"] })
        assertEquals(batchId(0), batchId(1))
        assertNotEquals(batchId(1), batchId(2))
    }

    @Test
    fun aBlockedGateSendsNothing() {
        append(1)
        assertNull(uploader().flush { false })
        assertTrue(transport.requests.isEmpty())
    }

    @Test
    fun envelopeUsesTheSentAtTimeAndANewUuidV7() {
        append(1)
        transport.replyStatuses("accepted")
        uploader().flush { true }
        val envelope = FakeTransport.envelope(transport.requests[0])
        assertTrue((envelope["sent_at"] as String).startsWith("2026-11-28T"))
        assertEquals('7', batchId(0)[14])
    }

    private fun uploader(settings: UploadSettings = UploadSettings()) =
        BatchUploader(
            store,
            InflightBatch(database),
            transport,
            target,
            Uuid7(Random(3)),
            Backoff(random),
            { now },
            settings,
        )

    private fun append(
        count: Int,
        size: Int = 0,
    ) {
        val start = store.count().toInt()
        repeat(count) {
            val index = start + it
            val padding = "x".repeat(maxOf(0, size - 20))
            store.append(now, "{\"i\":$index,\"p\":\"$padding\"}")
        }
    }

    private fun batchId(request: Int): String = batchIdOf(transport.requests[request])

    private fun batchIdOf(request: HttpRequest): String = FakeTransport.envelope(request)["batch_id"] as String

    private companion object {
        const val T0 = 1_795_838_880_000L
    }
}
