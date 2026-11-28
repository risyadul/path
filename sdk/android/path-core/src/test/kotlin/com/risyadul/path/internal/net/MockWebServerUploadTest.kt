package com.risyadul.path.internal.net

import com.risyadul.path.internal.Command
import com.risyadul.path.internal.CoreHarness
import com.risyadul.path.internal.SpecFiles
import com.risyadul.path.internal.store.PathDatabase
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okio.Buffer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import java.util.concurrent.TimeUnit
import java.util.zip.GZIPInputStream

/** Exercises the real HttpURLConnection transport against a local HTTP server. */
@RunWith(RobolectricTestRunner::class)
class MockWebServerUploadTest {
    private val server = MockWebServer().apply { start() }
    private val database = PathDatabase(RuntimeEnvironment.getApplication())
    private val endpoint = server.url("/").toString().trimEnd('/')

    @After
    fun close() {
        server.shutdown()
        database.close()
    }

    @Test
    fun uploadsAConformingGzippedBatchOverHttp() {
        server.enqueue(json("""{"kill_switch":false,"blocked_app_versions":[]}""").setHeader("ETag", "\"c1\""))
        server.enqueue(json("""{"results":[{"index":0,"status":"accepted"},{"index":1,"status":"accepted"}]}"""))
        val harness = optedInHarness()
        harness.screen("Home")
        harness.track("Paid", mapOf("amount" to 10))

        assertNull(harness.uploader.flush { true })

        val config = server.takeRequest(5, TimeUnit.SECONDS)!!
        assertEquals("GET", config.method)
        assertTrue(config.path!!.startsWith("/v1/config?app_version=1.2.0&sdk_name=path-android&sdk_version="))
        val batch = server.takeRequest(5, TimeUnit.SECONDS)!!
        assertEquals("POST", batch.method)
        assertEquals("/v1/batch", batch.path)
        assertEquals("Bearer wk_test", batch.getHeader("Authorization"))
        assertEquals("gzip", batch.getHeader("Content-Encoding"))
        val body = gunzip(batch.body)
        assertEquals(emptyList<String>(), SpecFiles.errors("conformance/batch-request.json", body))
        assertEquals(0L, harness.events.count())
    }

    @Test
    fun rateLimitResponsesKeepRowsAndHonourRetryAfter() {
        server.enqueue(json("""{"kill_switch":false,"blocked_app_versions":[]}"""))
        server.enqueue(
            json(
                """{"code":"rate_limited","message":"Too many requests"}""",
            ).setResponseCode(429).setHeader("Retry-After", "7"),
        )
        val harness = optedInHarness()
        harness.track("Paid")

        assertEquals(7_000L, harness.uploader.flush { true })
        assertEquals(1L, harness.events.count())
    }

    @Test
    fun anUnreachableServerIsANetworkFailure() {
        server.enqueue(json("""{"kill_switch":false,"blocked_app_versions":[]}"""))
        val harness = optedInHarness()
        harness.track("Paid")
        server.shutdown()

        val delay = harness.uploader.flush { true }

        assertTrue(delay != null && delay in 0L..1_000L)
        assertEquals(1L, harness.events.count())
    }

    @Test
    fun configNotModifiedIsServedFromTheCache() {
        server.enqueue(json("""{"kill_switch":true,"blocked_app_versions":[]}""").setHeader("ETag", "\"c1\""))
        server.enqueue(MockResponse().setResponseCode(304).setHeader("ETag", "\"c1\""))
        val first = optedInHarness()
        first.track("Dropped")

        val second = CoreHarness(database, UrlConnectionTransport(), endpoint = endpoint)
        second.track("Dropped Too")

        server.takeRequest(5, TimeUnit.SECONDS)
        assertEquals("\"c1\"", server.takeRequest(5, TimeUnit.SECONDS)!!.getHeader("If-None-Match"))
        assertEquals(0L, second.events.count())
    }

    @Test
    fun consecutiveRequestsReuseTheKeepAliveConnection() {
        repeat(2) { server.enqueue(json("""{"kill_switch":false,"blocked_app_versions":[]}""")) }
        server.enqueue(json("""{"code":"invalid_write_key","message":"no"}""").setResponseCode(400))
        server.enqueue(json("""{"kill_switch":false}"""))
        val transport = UrlConnectionTransport()
        val request = HttpRequest("GET", "$endpoint/v1/config", emptyMap())

        repeat(4) { transport.execute(request) }

        val sequence = (0 until 4).map { server.takeRequest(5, TimeUnit.SECONDS)!!.sequenceNumber }
        assertEquals(listOf(0, 1, 2, 3), sequence)
    }

    private fun optedInHarness(): CoreHarness =
        CoreHarness(database, UrlConnectionTransport(), endpoint = endpoint).also { it.send(Command.OptIn) }

    private fun json(body: String) = MockResponse().setHeader("Content-Type", "application/json").setBody(body)

    private fun gunzip(body: Buffer): String = GZIPInputStream(body.inputStream()).readBytes().toString(Charsets.UTF_8)
}
