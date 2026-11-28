package com.risyadul.path.internal.config

import com.risyadul.path.internal.net.FakeTransport
import com.risyadul.path.internal.net.UploadTarget
import com.risyadul.path.internal.store.PathDatabase
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import java.io.IOException

@RunWith(RobolectricTestRunner::class)
class ConfigFetcherTest {
    private val database = PathDatabase(RuntimeEnvironment.getApplication())
    private val transport = FakeTransport()
    private val target = UploadTarget("https://collector.example", "wk_test", "path-android/test")

    @After
    fun close() {
        database.close()
    }

    @Test
    fun requestsTheConfigWithEncodedQueryAndBearerKey() {
        transport.reply(200, KILL, mapOf("ETag" to "\"a\""))
        val config = fetcher(appVersion = "1.2.0 beta+1").fetch()

        val request = transport.requests.single()
        assertEquals("GET", request.method)
        assertEquals(
            "https://collector.example/v1/config?app_version=1.2.0+beta%2B1&sdk_name=path-android&sdk_version=0.1.0",
            request.url,
        )
        assertEquals("Bearer wk_test", request.headers["Authorization"])
        assertNull(request.headers["If-None-Match"])
        assertTrue(config!!.killSwitch)
    }

    @Test
    fun reusesTheEtagAndCachedBodyOnNotModified() {
        transport.reply(200, KILL, mapOf("ETag" to "\"a\""))
        transport.reply(304, null, mapOf("ETag" to "\"a\""))
        fetcher().fetch()

        val second = fetcher().fetch()

        assertEquals("\"a\"", transport.requests[1].headers["If-None-Match"])
        assertTrue(second!!.killSwitch)
        assertTrue(fetcher().cached()!!.killSwitch)
    }

    @Test
    fun theCacheIsKeyedByAppVersionSdkVersionEndpointAndWriteKey() {
        transport.reply(200, KILL, mapOf("ETag" to "\"a\""))
        fetcher().fetch()

        assertNull(fetcher(appVersion = "1.3.0").cached())
        assertNull(fetcher(sdkVersion = "0.2.0").cached())
        assertNull(fetcher(writeKey = "wk_other").cached())
        assertNull(fetcher(endpoint = "https://other.example").cached())

        transport.reply(200, OPEN)
        fetcher(appVersion = "1.3.0").fetch()
        assertNull(transport.requests[1].headers["If-None-Match"])
    }

    @Test
    fun failuresAndUnreadableBodiesKeepThePreviousCache() {
        transport.reply(200, KILL, mapOf("ETag" to "\"a\""))
        fetcher().fetch()
        transport.reply(500)
        transport.reply(200, "<html>portal</html>")
        transport.failWith(IOException("offline"))

        repeat(3) { assertNull(fetcher().fetch()) }
        assertTrue(fetcher().cached()!!.killSwitch)
    }

    @Test
    fun notModifiedWithoutACacheReturnsNull() {
        transport.reply(304)
        assertNull(fetcher().fetch())
        transport.reply(200, OPEN)
        assertFalse(fetcher().fetch()!!.killSwitch)
    }

    private fun fetcher(
        appVersion: String = "1.2.0",
        sdkVersion: String = "0.1.0",
        writeKey: String = "wk_test",
        endpoint: String = "https://collector.example",
    ) = ConfigFetcher(
        database,
        transport,
        UploadTarget(endpoint, writeKey, target.userAgent),
        appVersion,
        "path-android",
        sdkVersion,
    )

    private companion object {
        const val KILL = """{"kill_switch":true,"blocked_app_versions":[],"future":{"x":1}}"""
        const val OPEN = """{"kill_switch":false,"blocked_app_versions":[]}"""
    }
}
