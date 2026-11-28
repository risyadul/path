package com.risyadul.path.autocapture.okhttp

import com.risyadul.path.autocapture.internal.PathRedactor
import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.capture.NetworkData
import com.risyadul.path.internal.capture.NetworkErrorEvent
import com.risyadul.path.internal.capture.PathCapture
import okhttp3.Interceptor
import okhttp3.Request
import okhttp3.Response

/** Maps a request to a route template such as `/v1/orders/{id}`; return null to redact instead. */
public fun interface PathRouteTemplate {
    public fun templateOf(request: Request): String?
}

/**
 * Records a `$network_error` event for every response with status 400–599. Add it as an
 * application interceptor: `OkHttpClient.Builder().addInterceptor(PathOkHttpInterceptor())`.
 *
 * The event carries the method, the status, the time until the response headers arrived and the
 * URL path without query or fragment, with ids, emails and tokens replaced by `:id` (or the
 * [routeTemplate] result), plus the host as the `$host` property. Request and response bodies,
 * headers and query values are never read. Failures without a response (timeouts, no network) are
 * not recorded because the event schema requires an HTTP status. Requests and exceptions pass
 * through unchanged.
 */
public class PathOkHttpInterceptor
    @JvmOverloads
    constructor(
        private val routeTemplate: PathRouteTemplate? = null,
    ) : Interceptor {
        override fun intercept(chain: Interceptor.Chain): Response {
            val request = chain.request()
            val start = System.nanoTime()
            val response = chain.proceed(request)
            KillSwitch.guard { record(request, response.code, System.nanoTime() - start) }
            return response
        }

        private fun record(
            request: Request,
            status: Int,
            elapsedNanos: Long,
        ) {
            if (status !in MIN_STATUS..MAX_STATUS || !PathCapture.isRecording) return
            val template = routeTemplate?.templateOf(request)
            val method = request.method
            val host = request.url.host
            val segments = request.url.encodedPathSegments
            val durationMs = elapsedNanos / NANOS_PER_MILLI
            PathCapture.submit(System.currentTimeMillis()) {
                val path = PathRedactor.template(template) ?: PathRedactor.redact(segments)
                NetworkErrorEvent(EVENT, mapOf(HOST to host), NetworkData(method, path, status, durationMs))
            }
        }
    }

private const val EVENT = "\$network_error"
private const val HOST = "\$host"
private const val MIN_STATUS = 400
private const val MAX_STATUS = 599
private const val NANOS_PER_MILLI = 1_000_000.0
