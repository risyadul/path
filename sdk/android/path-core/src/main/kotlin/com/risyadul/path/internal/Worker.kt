package com.risyadul.path.internal

import android.os.Process
import java.util.concurrent.ConcurrentLinkedQueue
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.locks.LockSupport

/**
 * Single background thread fed by a lock-free queue. [offer] is safe on the main thread: it does
 * one CAS-based enqueue and an unpark, with no locks, disk or network. The queue is bounded; when
 * it is full new items are dropped and counted.
 */
internal class Worker<T : Any>(
    name: String,
    private val capacity: Int,
    private val onStart: () -> Unit,
    private val handle: (T) -> Unit,
) {
    private val queue = ConcurrentLinkedQueue<T>()
    private val pending = AtomicInteger()
    private val thread = Thread(::loop, name).apply { isDaemon = true }

    val dropped = AtomicLong()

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
        LockSupport.unpark(thread)
        return true
    }

    private fun loop() {
        KillSwitch.guard {
            Process.setThreadPriority(Process.THREAD_PRIORITY_BACKGROUND)
            onStart()
            while (!KillSwitch.isTripped) {
                val item = queue.poll()
                if (item == null) {
                    LockSupport.park(this)
                    continue
                }
                pending.decrementAndGet()
                handle(item)
            }
        }
        queue.clear()
    }
}
