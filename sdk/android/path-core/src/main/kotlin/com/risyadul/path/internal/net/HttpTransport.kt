package com.risyadul.path.internal.net

import java.io.IOException

internal class HttpRequest(
    val method: String,
    val url: String,
    val headers: Map<String, String>,
    val body: ByteArray? = null,
)

/** [headers] keys are lower-case; only the first value of each header is kept. */
internal class HttpResponse(
    val code: Int,
    val headers: Map<String, String>,
    val body: String?,
) {
    fun header(name: String): String? = headers[name.lowercase()]
}

internal fun interface HttpTransport {
    /** Performs one request; throws [IOException] for connection or protocol failures. */
    @Throws(IOException::class)
    fun execute(request: HttpRequest): HttpResponse
}
