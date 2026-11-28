package com.risyadul.path.internal

import android.os.Process
import java.util.concurrent.ConcurrentLinkedQueue
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.locks.LockSupport

/**
 * Single background thread fed by a lock-free queue. [offer] is safe on the main thread: it does
 * one CAS-based enqueue and, only when the worker is parked, an unpark, with no locks, disk or
 * network. The queue is bounded; when it is full new items are dropped and counted.
 *
 * The loop ends when [stop] is called or the kill switch trips; [onStop] then runs on the worker
 * thread so resources it owns are released by the thread that uses them.
 */
@Suppress("LongParameterList") // Lifecycle hooks plus an injectable unpark for tests.
internal class Worker<T : Any>(
    name: String,
    private val capacity: Int,
    private val onStart: () -> Unit,
    private val onStop: () -> Unit = {},
    private val unpark: (Thread) -> Unit = LockSupport::unpark,
    private val handle: (T) -> Unit,
) {
    private val queue = ConcurrentLinkedQueue<T>()
    private val pending = AtomicInteger()
    private val thread = Thread(::loop, name).apply { isDaemon = true }

    @Volatile
    private var isIdle = false

    @Volatile
    private var isStopped = false

    val dropped = AtomicLong()

    /** Calls queued but not yet taken by the worker. */
    val backlog: Int get() = pending.get()

    fun start() {
        thread.start()
    }

    fun offer(item: T): Boolean {
        if (pending.incrementAndGet() > capacity) {
            pending.decrementAndGet()
            dropped.incrementAndGet()
            return false
        }
        queue.offer(item)
        if (isIdle) unpark(thread)
        return true
    }

    /** Ends the loop after the current item; queued items are discarded. Callable from any thread. */
    fun stop() {
        isStopped = true
        LockSupport.unpark(thread)
    }

    fun awaitStopped(timeoutMillis: Long): Boolean {
        thread.join(timeoutMillis)
        return !thread.isAlive
    }

    private fun isRunning(): Boolean = !isStopped && !KillSwitch.isTripped

    private fun loop() {
        KillSwitch.guard {
            Process.setThreadPriority(Process.THREAD_PRIORITY_BACKGROUND)
            onStart()
            while (isRunning()) {
                val item = queue.poll()
                if (item == null) {
                    park()
                    continue
                }
                pending.decrementAndGet()
                handle(item)
            }
        }
        queue.clear()
        pending.set(0)
        runCatching(onStop)
    }

    /** Parks only after announcing it, re-checking the queue so an offer in between is not missed. */
    private fun park() {
        isIdle = true
        if (queue.isEmpty() && isRunning()) LockSupport.park(this)
        isIdle = false
    }
}
