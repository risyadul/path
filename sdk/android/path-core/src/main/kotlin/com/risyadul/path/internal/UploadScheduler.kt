package com.risyadul.path.internal

import android.net.TrafficStats
import android.os.Process
import java.util.concurrent.RejectedExecutionException
import java.util.concurrent.ScheduledExecutorService
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.ScheduledThreadPoolExecutor
import java.util.concurrent.ThreadFactory
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference

/** Schedules uploads and other network work off the worker thread. */
internal interface FlushScheduler {
    /** Runs one flush and returns the delay before the next one, 0 for "more now", or null when idle. */
    var flushTask: () -> Long?

    fun requestFlush()

    fun startPeriodic()

    fun stopPeriodic()

    /** Cancels a scheduled retry; the next flush runs when requested. */
    fun cancelRetry()

    fun execute(task: () -> Unit)
}

/**
 * Owns the single upload thread: coalesced flushes, retry timers and the foreground flush interval.
 * Called from SDK background threads only.
 */
internal class UploadScheduler(
    private val executor: ScheduledExecutorService,
    private val flushIntervalMillis: Long,
) : FlushScheduler {
    private val flushQueued = AtomicBoolean()
    private val periodic = AtomicReference<ScheduledFuture<*>?>()
    private val retry = AtomicReference<ScheduledFuture<*>?>()

    @Volatile
    override var flushTask: () -> Long? = { null }

    override fun requestFlush() {
        if (!flushQueued.compareAndSet(false, true)) return
        execute {
            flushQueued.set(false)
            val delay = flushTask()
            when {
                delay == null -> Unit
                delay <= 0L -> requestFlush()
                else -> scheduleRetry(delay)
            }
        }
    }

    override fun startPeriodic() {
        if (periodic.get() != null) return
        val future =
            whileRunning {
                executor.scheduleWithFixedDelay(
                    { KillSwitch.guard { requestFlush() } },
                    flushIntervalMillis,
                    flushIntervalMillis,
                    TimeUnit.MILLISECONDS,
                )
            } ?: return
        if (!periodic.compareAndSet(null, future)) future.cancel(false)
    }

    override fun stopPeriodic() {
        periodic.getAndSet(null)?.cancel(false)
    }

    override fun cancelRetry() {
        retry.getAndSet(null)?.cancel(false)
    }

    override fun execute(task: () -> Unit) {
        whileRunning { executor.execute { KillSwitch.guard { Storage.dropWhenFull(task) } } }
    }

    private fun scheduleRetry(delayMillis: Long) {
        val future =
            whileRunning {
                executor.schedule({ KillSwitch.guard { requestFlush() } }, delayMillis, TimeUnit.MILLISECONDS)
            } ?: return
        retry.getAndSet(future)?.cancel(false)
    }

    /** After [shutdown] late work is dropped; it is not an SDK failure. */
    private inline fun <T> whileRunning(submit: () -> T): T? =
        try {
            submit()
        } catch (_: RejectedExecutionException) {
            null
        }

    fun shutdown() {
        executor.shutdownNow()
    }

    /** Waits for a running upload or config fetch to finish after [shutdown]. */
    fun awaitTermination(timeoutMillis: Long): Boolean = executor.awaitTermination(timeoutMillis, TimeUnit.MILLISECONDS)

    companion object {
        private const val TRAFFIC_TAG = 0x50415448

        fun newExecutor(): ScheduledExecutorService {
            val factory =
                ThreadFactory { runnable ->
                    Thread(
                        {
                            Process.setThreadPriority(Process.THREAD_PRIORITY_BACKGROUND)
                            TrafficStats.setThreadStatsTag(TRAFFIC_TAG)
                            runnable.run()
                        },
                        "path-upload",
                    ).apply { isDaemon = true }
                }
            return ScheduledThreadPoolExecutor(1, factory).apply { removeOnCancelPolicy = true }
        }
    }
}
