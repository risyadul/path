package com.risyadul.path

import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.SpecFiles
import com.risyadul.path.internal.json.JsonReader
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.zip.GZIPInputStream

/**
 * End-to-end through the public API, the real worker and upload threads, SQLite and
 * HttpURLConnection. [Path] is a process singleton, so this class holds the only init test.
 */
@RunWith(RobolectricTestRunner::class)
class PathApiTest {
    private val batches = LinkedBlockingQueue<String>()
    private val server =
        MockWebServer().apply {
            dispatcher =
                object : Dispatcher() {
                    override fun dispatch(request: RecordedRequest): MockResponse =
                        when (request.path?.substringBefore('?')) {
                            "/v1/config" -> json("""{"kill_switch":false,"blocked_app_versions":[]}""")
                            "/v1/batch" -> acceptAll(request)
                            else -> MockResponse().setResponseCode(404)
                        }
                }
            start()
        }

    @After
    fun close() {
        server.shutdown()
    }

    @Test
    fun eventsRecordedAfterOptInReachTheCollector() {
        Path.track("Before Init")
        Path.init(
            RuntimeEnvironment.getApplication(),
            PathConfig("wk_e2e", server.url("/").toString(), debugLogging = true),
        )
        Path.init(RuntimeEnvironment.getApplication(), PathConfig("ignored", "https://ignored.example"))
        Path.track("Before Opt In")
        Path.optIn()
        Path.register(mapOf("build" to "test"))
        Path.register(null)
        Path.unregister(null)
        Path.screen(null)
        Path.screen("Home")
        Path.track(null)
        Path.track("Changed While Copied", ChangingMap)
        Path.track("Tapped", javaMap("button" to "pay", "count" to 2, null to "skipped", "none" to null))
        Path.alias(null)
        Path.identify(null)
        Path.identify("user-1", mapOf("plan" to "pro"))
        Path.flush()

        val received = ArrayList<Map<*, *>>()
        while (received.size < 3) {
            val body = batches.poll(10, TimeUnit.SECONDS) ?: break
            assertEquals(emptyList<String>(), SpecFiles.errors("conformance/batch-request.json", body))
            val envelope = JsonReader.parse(body) as Map<*, *>
            (envelope["events"] as List<*>).forEach { received.add(it as Map<*, *>) }
        }

        assertEquals(listOf("Home", "Tapped", "\$identify"), received.map { it["event"] })
        assertEquals(mapOf("build" to "test", "button" to "pay", "count" to "2"), received[1]["properties"])
        assertEquals("user-1", received[2]["user_id"])
        assertFalse("kill switch tripped", KillSwitch.isTripped)
        assertTrue(server.requestCount >= 2)
    }

    /** A Java map with a null key, which Kotlin's type system would not allow. */
    @Suppress("UNCHECKED_CAST")
    private fun javaMap(vararg entries: Pair<String?, Any?>): Map<String, Any?> =
        LinkedHashMap<String?, Any?>().apply { entries.forEach { put(it.first, it.second) } } as Map<String, Any?>

    /** Behaves like a map another thread changes while Path copies it. */
    private object ChangingMap : AbstractMap<String, Any?>() {
        override val entries: Set<Map.Entry<String, Any?>>
            get() = throw ConcurrentModificationException()
        override val size: Int get() = 1
    }

    private fun acceptAll(request: RecordedRequest): MockResponse {
        val body = GZIPInputStream(request.body.inputStream()).readBytes().toString(Charsets.UTF_8)
        batches.add(body)
        val count = ((JsonReader.parse(body) as Map<*, *>)["events"] as List<*>).size
        val results = (0 until count).joinToString(",") { """{"index":$it,"status":"accepted"}""" }
        return json("""{"results":[$results]}""")
    }

    private fun json(body: String) = MockResponse().setHeader("Content-Type", "application/json").setBody(body)
}
