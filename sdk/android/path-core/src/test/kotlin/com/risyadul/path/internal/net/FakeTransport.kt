package com.risyadul.path.internal.net

import com.risyadul.path.internal.json.JsonReader
import java.io.IOException
import java.util.zip.GZIPInputStream

internal class FakeTransport : HttpTransport {
    val requests = ArrayList<HttpRequest>()
    private val replies = ArrayDeque<(HttpRequest) -> HttpResponse>()

    fun reply(
        code: Int,
        body: String? = null,
        headers: Map<String, String> = emptyMap(),
    ) {
        replies.addLast { HttpResponse(code, headers.mapKeys { it.key.lowercase() }, body) }
    }

    /** Replies with one per-event status for each event in the request, in order. */
    fun replyStatuses(vararg statuses: String) {
        replies.addLast { request ->
            val count = events(request).size
            check(count == statuses.size) { "expected ${statuses.size} events, got $count" }
            val results =
                statuses.mapIndexed { index, status ->
                    val reason = if (status == "drop") ",\"reason\":\"invalid\"" else ""
                    "{\"index\":$index,\"status\":\"$status\"$reason}"
                }
            HttpResponse(200, emptyMap(), "{\"results\":[${results.joinToString(",")}]}")
        }
    }

    fun failWith(failure: IOException) {
        replies.addLast { throw failure }
    }

    override fun execute(request: HttpRequest): HttpResponse {
        requests.add(request)
        return checkNotNull(replies.removeFirstOrNull()) { "unexpected request to ${request.url}" }(request)
    }

    companion object {
        fun body(request: HttpRequest): String =
            GZIPInputStream(checkNotNull(request.body).inputStream()).readBytes().toString(Charsets.UTF_8)

        fun envelope(request: HttpRequest): Map<*, *> = JsonReader.parse(body(request)) as Map<*, *>

        fun events(request: HttpRequest): List<Map<*, *>> =
            (envelope(request)["events"] as List<*>).map { it as Map<*, *> }
    }
}
