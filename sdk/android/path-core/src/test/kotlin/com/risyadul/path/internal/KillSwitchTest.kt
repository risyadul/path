package com.risyadul.path.internal

import com.risyadul.path.Path
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger

@RunWith(RobolectricTestRunner::class)
class KillSwitchTest {
    @Before
    @After
    fun resetSwitch() {
        KillSwitch.resetForTest()
    }

    @Test
    fun guardSwallowsEveryThrowableAndTripsOnce() {
        val listenerCalls = AtomicInteger()
        KillSwitch.addListener { listenerCalls.incrementAndGet() }

        KillSwitch.guard { throw StackOverflowError("internal") }
        KillSwitch.guard { throw IllegalStateException("second") }

        assertTrue(KillSwitch.isTripped)
        assertEquals(1, listenerCalls.get())
        var ran = false
        KillSwitch.guard { ran = true }
        assertFalse(ran)
    }

    @Test
    fun aFailingListenerDoesNotEscape() {
        KillSwitch.addListener { throw IllegalStateException("listener") }
        KillSwitch.trip(RuntimeException("internal"))
        assertTrue(KillSwitch.isTripped)
    }

    @Test
    fun aWorkerFailureTripsTheSwitchAndStopsProcessing() {
        val handled = AtomicInteger()
        val stopped = CountDownLatch(1)
        KillSwitch.addListener { stopped.countDown() }
        val worker =
            Worker<Int>("test-worker", 10, onStart = {}) { item ->
                handled.incrementAndGet()
                check(item != 2) { "internal failure" }
            }
        worker.start()
        worker.offer(1)
        worker.offer(2)

        assertTrue(stopped.await(5, TimeUnit.SECONDS))
        worker.offer(3)
        Thread.sleep(50)
        assertEquals(2, handled.get())
    }

    @Test
    fun aBootFailureTripsTheSwitch() {
        val stopped = CountDownLatch(1)
        KillSwitch.addListener { stopped.countDown() }
        Worker<Int>("test-worker", 10, onStart = { error("cannot open database") }) {}.start()
        assertTrue(stopped.await(5, TimeUnit.SECONDS))
    }

    @Test
    fun offersWakeTheWorkerOnlyWhenItIsIdle() {
        val wakeups = AtomicInteger()
        val handled = AtomicInteger()
        val busy = CountDownLatch(1)
        val release = CountDownLatch(1)
        val worker =
            Worker<Int>("test-worker", 100, onStart = {}, unpark = { thread ->
                wakeups.incrementAndGet()
                java.util.concurrent.locks.LockSupport
                    .unpark(thread)
            }) { item ->
                if (item == 0) {
                    busy.countDown()
                    release.await()
                }
                handled.incrementAndGet()
            }
        worker.start()
        Thread.sleep(50)
        worker.offer(0)
        assertTrue(busy.await(5, TimeUnit.SECONDS))
        val beforeBurst = wakeups.get()
        repeat(20) { worker.offer(it + 1) }
        assertEquals(beforeBurst, wakeups.get())
        release.countDown()

        val deadline = System.currentTimeMillis() + 5_000
        while (handled.get() < 21 && System.currentTimeMillis() < deadline) Thread.sleep(5)
        assertEquals(21, handled.get())
        worker.stop()
    }

    @Test
    fun aStoppedWorkerRunsItsStopHookOnItsOwnThread() {
        val stopThread =
            java.util.concurrent.atomic
                .AtomicReference<String>()
        val worker =
            Worker<Int>("test-worker", 10, onStart = {}, onStop = { stopThread.set(Thread.currentThread().name) }) {}
        worker.start()
        worker.stop()
        assertTrue(worker.awaitStopped(5_000))
        assertEquals("test-worker", stopThread.get())
    }

    @Test
    fun aFullQueueDropsInsteadOfBlocking() {
        val release = CountDownLatch(1)
        val worker = Worker<Int>("test-worker", 2, onStart = { release.await() }) {}
        worker.start()
        repeat(5) { worker.offer(it) }
        assertEquals(3L, worker.dropped.get())
        release.countDown()
    }

    @Test
    fun scheduledWorkFailuresTripTheSwitch() {
        val executor = Executors.newSingleThreadScheduledExecutor()
        val stopped = CountDownLatch(1)
        KillSwitch.addListener { stopped.countDown() }
        UploadScheduler(executor, 1_000).execute { error("upload bug") }
        assertTrue(stopped.await(5, TimeUnit.SECONDS))
        executor.shutdownNow()
    }

    @Test
    fun aStoppedSchedulerIgnoresLateWork() {
        val scheduler = UploadScheduler(Executors.newSingleThreadScheduledExecutor(), 1_000)
        scheduler.flushTask = { 5_000L }
        scheduler.shutdown()

        scheduler.execute { error("must not run") }
        scheduler.requestFlush()
        scheduler.startPeriodic()

        assertFalse(KillSwitch.isTripped)
    }

    @Test
    fun publicCallsNeverThrowAfterTheSwitchTrips() {
        KillSwitch.trip(RuntimeException("internal"))
        Path.track("Event", mapOf("k" to "v"))
        Path.screen("Home")
        Path.identify("user")
        Path.alias("user-2")
        Path.register(mapOf("a" to 1))
        Path.unregister("a")
        Path.optIn()
        Path.optOut()
        Path.flush()
        Path.reset()
    }
}
