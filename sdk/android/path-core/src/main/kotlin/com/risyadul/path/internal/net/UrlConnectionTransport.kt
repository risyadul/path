package com.risyadul.path.internal.net

import java.io.IOException
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URL

/** [HttpTransport] over the platform's HttpURLConnection; call only from SDK background threads. */
internal class UrlConnectionTransport(
    private val connectTimeoutMillis: Int = CONNECT_TIMEOUT_MILLIS,
    private val readTimeoutMillis: Int = READ_TIMEOUT_MILLIS,
) : HttpTransport {
    override fun execute(request: HttpRequest): HttpResponse {
        val connection = URL(request.url).openConnection() as? HttpURLConnection ?: throw IOException("Not an HTTP URL")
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
            return HttpResponse(code, headersOf(connection), body)
        } finally {
            connection.disconnect()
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

    private fun readCapped(stream: InputStream): String {
        val buffer = java.io.ByteArrayOutputStream()
        val chunk = ByteArray(CHUNK_BYTES)
        while (buffer.size() < MAX_RESPONSE_BYTES) {
            val read = stream.read(chunk)
            if (read < 0) break
            buffer.write(chunk, 0, minOf(read, MAX_RESPONSE_BYTES - buffer.size()))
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
