package com.risyadul.path.internal.net

import java.io.IOException
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLConnection

/** [HttpTransport] over the platform's HttpURLConnection; call only from SDK background threads. */
internal class UrlConnectionTransport(
    private val connectTimeoutMillis: Int = CONNECT_TIMEOUT_MILLIS,
    private val readTimeoutMillis: Int = READ_TIMEOUT_MILLIS,
    private val open: (String) -> URLConnection = { URL(it).openConnection() },
) : HttpTransport {
    /**
     * Reads the response body to the end and closes its stream so the connection returns to the
     * keep-alive pool. Only a failed exchange disconnects, because its socket cannot be reused.
     */
    override fun execute(request: HttpRequest): HttpResponse {
        val connection = open(request.url) as? HttpURLConnection ?: throw IOException("Not an HTTP URL")
        var isComplete = false
        try {
            connection.requestMethod = request.method
            connection.connectTimeout = connectTimeoutMillis
            connection.readTimeout = readTimeoutMillis
            connection.instanceFollowRedirects = false
            connection.useCaches = false
            request.headers.forEach { (name, value) -> connection.setRequestProperty(name, value) }
            request.body?.let { body ->
                connection.doOutput = true
                connection.setFixedLengthStreamingMode(body.size)
                connection.outputStream.use { it.write(body) }
            }
            val code = connection.responseCode
            val stream = if (code >= HTTP_ERROR) connection.errorStream else bodyStream(connection)
            val body = stream?.use(::readCapped)
            val response = HttpResponse(code, headersOf(connection), body)
            isComplete = true
            return response
        } finally {
            if (!isComplete) connection.disconnect()
        }
    }

    private fun bodyStream(connection: HttpURLConnection): InputStream? =
        try {
            connection.inputStream
        } catch (_: IOException) {
            null
        }

    private fun headersOf(connection: HttpURLConnection): Map<String, String> {
        val result = HashMap<String, String>()
        connection.headerFields.forEach { (name, values) ->
            if (name != null && values.isNotEmpty() && name.lowercase() !in result) result[name.lowercase()] = values[0]
        }
        return result
    }

    /** Keeps at most [MAX_RESPONSE_BYTES] but drains the rest so the connection can be reused. */
    private fun readCapped(stream: InputStream): String {
        val buffer = java.io.ByteArrayOutputStream()
        val chunk = ByteArray(CHUNK_BYTES)
        while (true) {
            val read = stream.read(chunk)
            if (read < 0) break
            val room = MAX_RESPONSE_BYTES - buffer.size()
            if (room > 0) buffer.write(chunk, 0, minOf(read, room))
        }
        return buffer.toString("UTF-8")
    }

    private companion object {
        const val CONNECT_TIMEOUT_MILLIS = 10_000
        const val READ_TIMEOUT_MILLIS = 20_000
        const val HTTP_ERROR = 400
        const val CHUNK_BYTES = 8 * 1024
        const val MAX_RESPONSE_BYTES = 1024 * 1024
    }
}
