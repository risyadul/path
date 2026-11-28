package com.risyadul.path.autocapture

import android.os.Looper
import android.os.SystemClock
import android.view.MotionEvent
import com.risyadul.path.Path
import com.risyadul.path.PathConfig
import com.risyadul.path.autocapture.internal.TapTestActivity
import com.risyadul.path.autocapture.okhttp.PathOkHttpInterceptor
import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.capture.PathCapture
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.json.JSONArray
import org.json.JSONObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import java.time.Duration
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.zip.GZIPInputStream

/**
 * Taps, screens and network errors through the public APIs, the real `path-core` worker, SQLite
 * and uploader, validated against spec/schema/v1/conformance. [Path] is a process singleton, so
 * this class holds the only init test of this module.
 */
@RunWith(RobolectricTestRunner::class)
@Config(qualifiers = "w400dp-h1000dp-mdpi")
class AutocaptureEndToEndTest {
    private val batches = LinkedBlockingQueue<String>()
    private val collector = server { request -> collect(request) }
    private val api =
        server { request ->
            when (request.path?.substringBefore('?')) {
                "/v1/users/12345/orders" -> MockResponse().setResponseCode(404)
                "/v1/health" -> MockResponse().setResponseCode(200)
                else -> MockResponse().setResponseCode(503)
            }
        }

    @After
    fun close() {
        collector.shutdown()
        api.shutdown()
    }

    @Test
    fun autocapturedEventsConformAndReachTheCollector() {
        val application = RuntimeEnvironment.getApplication()
        Path.init(application, PathConfig("wk_e2e", collector.url("/").toString()))
        PathAutocapture.install(application, PathAutocaptureConfig())
        Path.optIn()
        waitUntil { PathCapture.isRecording }

        val activity = Robolectric.buildActivity(TapTestActivity::class.java).setup().get()
        shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(200))
        tap(activity, activity.rowCenterY(1))
        tap(activity, activity.rowCenterY(5))
        val client = OkHttpClient.Builder().addInterceptor(PathOkHttpInterceptor()).build()
        listOf("/v1/users/12345/orders?token=abc#frag", "/v1/health", "/v1/a1b2c3d4e5f6/sync").forEach { path ->
            client.newCall(Request.Builder().url(api.url(path)).build()).execute().close()
        }
        Path.flush()

        val events = receive(count = 5)
        val byType = events.groupBy { it.getString("type") }
        assertEquals(listOf("TapTestActivity"), byType.getValue("screen").map { it.getString("event") })

        val taps = byType.getValue("autocapture")
        assertEquals(listOf("\$tap", "\$tap"), taps.map { it.getString("event") })
        val pay = taps[0].getJSONObject("element")
        assertEquals("Button", pay.getJSONArray("nodes").getJSONObject(0).getString("class"))
        assertEquals("Pay now", pay.getJSONArray("nodes").getJSONObject(0).getString("text"))
        assertTrue(pay.getString("selector"), pay.getString("selector").startsWith("[root]>"))
        assertEquals("TapTestActivity", taps[0].getJSONObject("screen").getString("name"))
        assertEquals("false", taps[0].getJSONObject("properties").getString("\$dead_tap"))
        assertEquals("true", taps[1].getJSONObject("properties").getString("\$dead_tap"))

        val errors = byType.getValue("network_error").map { it.getJSONObject("network") }
        assertEquals(listOf("/v1/users/:id/orders", "/v1/:id/sync"), errors.map { it.getString("path") })
        assertEquals(listOf(404, 503), errors.map { it.getInt("status") })
        assertEquals("GET", errors[0].getString("method"))
        assertFalse("kill switch tripped", KillSwitch.isTripped)
    }

    private fun tap(
        activity: TapTestActivity,
        y: Float,
    ) {
        val down = SystemClock.uptimeMillis()
        listOf(MotionEvent.ACTION_DOWN to down, MotionEvent.ACTION_UP to down + 30).forEach { (action, time) ->
            val event = MotionEvent.obtain(down, time, action, 40f, y, 0)
            activity.window.callback.dispatchTouchEvent(event)
            event.recycle()
        }
        shadowOf(Looper.getMainLooper()).idle()
    }

    private fun receive(count: Int): List<JSONObject> {
        val received = ArrayList<JSONObject>()
        while (received.size < count) {
            val body = batches.poll(10, TimeUnit.SECONDS) ?: break
            assertEquals(emptyList<String>(), SpecFiles.errors("conformance/batch-request.json", body))
            val events = JSONObject(body).getJSONArray("events")
            for (i in 0 until events.length()) {
                val event = events.getJSONObject(i)
                assertEquals(emptyList<String>(), SpecFiles.errors("conformance/event.json", event.toString()))
                received.add(event)
            }
        }
        assertEquals(count, received.size)
        return received
    }

    private fun collect(request: RecordedRequest): MockResponse =
        when (request.path?.substringBefore('?')) {
            "/v1/config" -> json("""{"kill_switch":false,"blocked_app_versions":[]}""")
            "/v1/batch" -> {
                val body = GZIPInputStream(request.body.inputStream()).readBytes().toString(Charsets.UTF_8)
                batches.add(body)
                val count = JSONObject(body).getJSONArray("events").length()
                val results =
                    JSONArray((0 until count).map { JSONObject(mapOf("index" to it, "status" to "accepted")) })
                json(JSONObject(mapOf("results" to results)).toString())
            }
            else -> MockResponse().setResponseCode(404)
        }

    private fun json(body: String) = MockResponse().setHeader("Content-Type", "application/json").setBody(body)

    private fun server(handle: (RecordedRequest) -> MockResponse) =
        MockWebServer().apply {
            dispatcher =
                object : Dispatcher() {
                    override fun dispatch(request: RecordedRequest): MockResponse = handle(request)
                }
            start()
        }

    private fun waitUntil(condition: () -> Boolean) {
        val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(10)
        while (!condition() && System.nanoTime() < deadline) Thread.sleep(10)
        shadowOf(Looper.getMainLooper()).idle()
    }
}
