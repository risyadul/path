package com.risyadul.path.internal.net

import com.risyadul.path.internal.Iso8601
import com.risyadul.path.internal.PathLog
import com.risyadul.path.internal.Uuid7
import com.risyadul.path.internal.store.EventStore
import com.risyadul.path.internal.store.StoredEvent
import java.io.IOException
import java.util.concurrent.atomic.AtomicLong

internal class UploadSettings(
    val maxBatchEvents: Int = MAX_BATCH_EVENTS,
    /** Stays below the collector's 2.5 MB uncompressed batch limit. */
    val maxBatchBytes: Long = MAX_BATCH_BYTES,
    val maxBatchesPerFlush: Int = MAX_BATCHES_PER_FLUSH,
) {
    private companion object {
        const val MAX_BATCH_EVENTS = 50
        const val MAX_BATCH_BYTES = 2_000_000L
        const val MAX_BATCHES_PER_FLUSH = 100
    }
}

internal class UploadTarget(
    val endpoint: String,
    val writeKey: String,
    val userAgent: String,
)

/**
 * Sends queued events to `POST {endpoint}/v1/batch`. Rows are deleted only for per-event
 * `accepted` or `drop` results (matched by index) or when a payload 4xx rejects the batch;
 * 408, 429, 5xx, unreadable responses, network failures and `retry` results keep them and back
 * off. 401, 403, 404 and 407 mean the write key or endpoint is wrong: uploads pause for the rest
 * of the process (or until a config fetch succeeds) and the rows stay queued.
 *
 * A batch keeps its `batch_id` until every row in it is resolved: retries resend exactly its
 * remaining rows, even after process death. Only a 413 (nothing stored) starts a new batch id.
 * Confined to the single upload thread.
 */
@Suppress("LongParameterList", "TooManyFunctions") // Injected collaborators; one handler per response class.
internal class BatchUploader(
    private val store: EventStore,
    private val inflight: InflightBatch,
    private val transport: HttpTransport,
    private val target: UploadTarget,
    private val uuid: Uuid7,
    private val backoff: Backoff,
    private val clock: () -> Long,
    private val settings: UploadSettings = UploadSettings(),
) {
    private class Batch(
        val id: String,
        val rows: List<StoredEvent>,
    )

    private sealed interface Step {
        object Empty : Step

        object Progress : Step

        class Failure(
            val delayMillis: Long,
            val isNetwork: Boolean,
        ) : Step
    }

    var batchLimit: Int = settings.maxBatchEvents
        private set

    /** True after an auth or routing error until [resume] or the next process start. */
    var isPaused: Boolean = false
        private set
    private var hasLoggedPause = false
    private var attempt = 0
    private var nextAttemptAt = 0L
    private var lastFailureWasNetwork = false

    val droppedByServer = AtomicLong()
    val droppedByRejection = AtomicLong()

    /**
     * Sends batches until the queue is empty, uploads are no longer allowed, or a batch fails.
     * Returns the delay before the next attempt, 0 when more rows are waiting, or null when idle.
     */
    fun flush(isAllowed: () -> Boolean): Long? {
        var outcome: Long? = 0L
        var batches = 0
        var isSending = true
        while (isSending && batches < settings.maxBatchesPerFlush) {
            batches++
            val now = clock()
            val step =
                when {
                    !isAllowed() || isPaused -> Step.Empty
                    now < nextAttemptAt -> Step.Failure(nextAttemptAt - now, lastFailureWasNetwork)
                    else -> sendOne(now)
                }
            when (step) {
                Step.Progress -> {
                    attempt = 0
                    lastFailureWasNetwork = false
                }
                Step.Empty -> outcome = null
                is Step.Failure -> outcome = step.delayMillis
            }
            isSending = step == Step.Progress
        }
        return outcome
    }

    /** A regained network cancels a backoff caused by a network failure, never a server-requested one. */
    fun onNetworkAvailable() {
        if (lastFailureWasNetwork) nextAttemptAt = 0L
    }

    /** A successful config fetch shows the key and endpoint work again. */
    fun resume() {
        isPaused = false
    }

    /** Forgets the in-flight batch and any backoff, after opt-out deleted the queue. */
    fun reset() {
        inflight.clear()
        attempt = 0
        nextAttemptAt = 0L
        lastFailureWasNetwork = false
        batchLimit = settings.maxBatchEvents
    }

    /** The in-flight rows that are still queued, else a new batch of the oldest rows. */
    private fun nextBatch(now: Long): Batch? = resumeInflight() ?: newBatch(now)

    private fun resumeInflight(): Batch? {
        val entry = inflight.current() ?: return null
        val rows = store.byIds(entry.ids)
        if (rows.isEmpty()) {
            inflight.clear()
            return null
        }
        inflight.retain(rows.map(StoredEvent::id))
        return Batch(entry.batchId, rows)
    }

    private fun newBatch(now: Long): Batch? {
        val rows = store.oldest(batchLimit, settings.maxBatchBytes)
        if (rows.isEmpty()) return null
        val batch = Batch(uuid.next(now), rows)
        inflight.start(batch.id, rows.map(StoredEvent::id))
        return batch
    }

    private fun sendOne(now: Long): Step {
        val batch = nextBatch(now)
        if (batch == null) {
            batchLimit = settings.maxBatchEvents
            return Step.Empty
        }
        val rows = batch.rows
        val request =
            HttpRequest(
                method = "POST",
                url = "${target.endpoint}/v1/batch",
                headers =
                    mapOf(
                        "Authorization" to "Bearer ${target.writeKey}",
                        "Content-Type" to "application/json",
                        "Content-Encoding" to "gzip",
                        "User-Agent" to target.userAgent,
                    ),
                body = BatchCodec.gzip(BatchCodec.envelope(Iso8601.format(now), batch.id, rows)),
            )
        val step =
            try {
                handle(now, rows, transport.execute(request))
            } catch (failure: IOException) {
                PathLog.debug("Batch upload failed: ${failure.javaClass.simpleName}")
                failure(null, isNetwork = true)
            }
        if (step is Step.Failure) {
            attempt++
            lastFailureWasNetwork = step.isNetwork
            nextAttemptAt = now + step.delayMillis
        }
        return step
    }

    private fun handle(
        now: Long,
        rows: List<StoredEvent>,
        response: HttpResponse,
    ): Step {
        val code = response.code
        PathLog.debug("Batch of ${rows.size} events: HTTP $code")
        return when {
            code in HTTP_OK_RANGE -> applyResults(rows, response.body)
            code in PAUSE_CODES -> pause(code)
            code == HTTP_TOO_LARGE -> shrink(rows)
            code == HTTP_TIMEOUT || code == HTTP_TOO_MANY || code in HTTP_SERVER_RANGE ->
                failure(Backoff.parseRetryAfter(response.header("Retry-After"), now), isNetwork = false)
            code in HTTP_CLIENT_RANGE -> discard(rows)
            else -> failure(null, isNetwork = false)
        }
    }

    private fun applyResults(
        rows: List<StoredEvent>,
        body: String?,
    ): Step {
        val statuses = BatchCodec.statuses(body, rows.size) ?: return failure(null, isNetwork = false)
        val remove = ArrayList<Long>(rows.size)
        val keep = ArrayList<Long>(rows.size)
        rows.forEachIndexed { index, row ->
            val status = statuses[index]
            val isResolved = status == BatchCodec.STATUS_ACCEPTED || status == BatchCodec.STATUS_DROP
            if (isResolved) remove.add(row.id) else keep.add(row.id)
            if (status == BatchCodec.STATUS_DROP) droppedByServer.incrementAndGet()
        }
        store.delete(remove)
        if (keep.isNotEmpty()) {
            inflight.retain(keep)
            return failure(null, isNetwork = false)
        }
        inflight.clear()
        return Step.Progress
    }

    /** 401/403/404/407: a configuration problem; keep the rows and stop uploading. */
    private fun pause(code: Int): Step {
        isPaused = true
        if (!hasLoggedPause) {
            hasLoggedPause = true
            PathLog.error("Uploads paused for this process after HTTP $code: check the write key and endpoint")
        }
        return Step.Empty
    }

    /** 413: halve the batch under a new batch id; a single event that is still too large can never be sent. */
    private fun shrink(rows: List<StoredEvent>): Step {
        if (rows.size == 1) return discard(rows)
        inflight.clear()
        batchLimit = maxOf(1, rows.size / 2)
        return Step.Progress
    }

    private fun discard(rows: List<StoredEvent>): Step {
        store.delete(rows.map(StoredEvent::id))
        droppedByRejection.addAndGet(rows.size.toLong())
        inflight.clear()
        return Step.Progress
    }

    private fun failure(
        retryAfterMillis: Long?,
        isNetwork: Boolean,
    ): Step {
        val delay = maxOf(backoff.delayMillis(attempt), retryAfterMillis ?: 0L)
        PathLog.debug("Retrying batch in $delay ms")
        return Step.Failure(delay, isNetwork)
    }

    private companion object {
        const val HTTP_TIMEOUT = 408
        const val HTTP_TOO_LARGE = 413
        const val HTTP_TOO_MANY = 429
        val PAUSE_CODES = setOf(401, 403, 404, 407)
        val HTTP_OK_RANGE = 200..299
        val HTTP_CLIENT_RANGE = 400..499
        val HTTP_SERVER_RANGE = 500..599
    }
}
