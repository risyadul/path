package com.risyadul.path.internal.net

import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.HttpURLConnection
import java.net.URL

/** Android's HttpURLConnection closes the socket on disconnect(), so a normal exchange must not call it. */
class UrlConnectionTransportTest {
    @Test
    fun aCompleteExchangeDrainsAndClosesTheBodyWithoutDisconnecting() {
        for (code in listOf(200, 400, 503)) {
            val connection = FakeConnection(code, "x".repeat(2 * 1024 * 1024))
            val response = UrlConnectionTransport { connection }.execute(request())

            assertEquals(code, response.code)
            assertEquals(1024 * 1024, response.body?.length)
            assertEquals(0, connection.disconnects)
            assertEquals(true, connection.body.isClosed)
            assertEquals(0, connection.body.available())
        }
    }

    @Test
    fun aFailedExchangeDisconnects() {
        val connection = FakeConnection(200, "", failure = IOException("reset"))
        assertThrows(IOException::class.java) { UrlConnectionTransport { connection }.execute(request()) }
        assertEquals(1, connection.disconnects)
    }

    private fun request() = HttpRequest("POST", "https://collector.example/v1/batch", mapOf("A" to "b"), byteArrayOf(1))

    private class TrackedStream(
        text: String,
    ) : ByteArrayInputStream(text.toByteArray()) {
        var isClosed = false

        override fun close() {
            isClosed = true
        }
    }

    private class FakeConnection(
        private val code: Int,
        text: String,
        private val failure: IOException? = null,
    ) : HttpURLConnection(URL("https://collector.example/v1/batch")) {
        val body = TrackedStream(text)
        var disconnects = 0

        override fun connect() = Unit

        override fun usingProxy(): Boolean = false

        override fun disconnect() {
            disconnects++
        }

        override fun getOutputStream(): OutputStream = ByteArrayOutputStream()

        override fun getResponseCode(): Int = failure?.let { throw it } ?: code

        override fun getInputStream(): InputStream = body

        override fun getErrorStream(): InputStream = body

        override fun getHeaderFields(): Map<String?, List<String>> = mapOf(null to listOf("HTTP/1.1 $code"))
    }
}
