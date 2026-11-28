package com.risyadul.path.internal

import android.app.Application
import android.content.Context
import android.os.Process
import com.risyadul.path.BuildConfig
import com.risyadul.path.PathConfig
import com.risyadul.path.internal.config.ConfigFetcher
import com.risyadul.path.internal.net.Backoff
import com.risyadul.path.internal.net.BatchUploader
import com.risyadul.path.internal.net.InflightBatch
import com.risyadul.path.internal.net.UploadTarget
import com.risyadul.path.internal.net.UrlConnectionTransport
import com.risyadul.path.internal.platform.AndroidContext
import com.risyadul.path.internal.platform.AppLifecycle
import com.risyadul.path.internal.platform.NetworkMonitor
import com.risyadul.path.internal.store.EventStore
import com.risyadul.path.internal.store.OptOutMarker
import com.risyadul.path.internal.store.PathDatabase
import com.risyadul.path.internal.store.StateStore
import java.util.Random
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger

/**
 * Process-wide SDK instance. Construction and [start] are cheap enough for the main thread: they
 * allocate the worker, register the activity callbacks and start the worker thread. Everything
 * else is built on the worker in [boot].
 *
 * [shutdown] (also run when the kill switch trips) unregisters the activity callbacks and stops
 * the worker; the worker then unregisters the network callback, stops the upload thread and
 * closes the database.
 *
 * Opt-out outlives the worker: an opt-out the worker never handled is applied when it stops, and
 * one made after the kill switch tripped runs on a short-lived background thread.
 */
internal class Runtime(
    private val context: Context,
    private val config: PathConfig,
) {
    private val worker =
        Worker<Command>(WORKER_NAME, QUEUE_CAPACITY, onStart = ::boot, onStop = ::release, handle = ::dispatch)
    private val lifecycle =
        (context as? Application)?.let { application ->
            AppLifecycle(application) { isForeground ->
                submit(Command.Foreground(System.currentTimeMillis(), isForeground))
            }
        }
    private val onKillSwitch: () -> Unit = ::shutdown
    private val booted = CountDownLatch(1)
    private val unhandledOptOuts = AtomicInteger()
    private val isOptingOutAfterKillSwitch = AtomicBoolean()

    // Written by the worker during boot, read by the worker when it stops and by capture modules.
    @Volatile
    private var core: Core? = null
    private var database: PathDatabase? = null
    private var network: NetworkMonitor? = null
    private var scheduler: UploadScheduler? = null

    /** Calls queued for the worker but not yet handled. */
    val backlog: Int get() = worker.backlog

    val isDatabaseOpen: Boolean get() = database?.isClosed == false

    /** See [com.risyadul.path.internal.capture.PathCapture.isRecording]; true while booting. */
    val isRecording: Boolean get() = core?.isRecording ?: true

    fun start() {
        // Registered on the calling (usually main) thread so no activity start is missed while
        // the worker boots; the SDK's own threads never touch this list.
        lifecycle?.register()
        KillSwitch.addListener(onKillSwitch)
        worker.start()
    }

    fun submit(command: Command) {
        if (command === Command.OptOut) unhandledOptOuts.incrementAndGet()
        if (!worker.offer(command)) PathLog.debug("Command queue full; call dropped")
        // The kill switch may have stopped the worker before it took this opt-out.
        if (command === Command.OptOut && KillSwitch.isTripped) optOutAfterKillSwitch()
    }

    /**
     * Opts out once the kill switch has stopped the worker. Callable from any thread: it starts at
     * most one short-lived background thread per process (opting back in is impossible after the
     * switch trips), which writes the opt-out marker and, if the database still opens, the
     * opted-out state and an empty queue.
     */
    fun optOutAfterKillSwitch() {
        if (!isOptingOutAfterKillSwitch.compareAndSet(false, true)) return
        val thread =
            Thread({
                runCatching { Process.setThreadPriority(Process.THREAD_PRIORITY_BACKGROUND) }
                val database = PathDatabase(context)
                forceOptOut(database)
                runCatching { database.close() }
            }, OPT_OUT_THREAD_NAME)
        thread.isDaemon = true
        thread.start()
    }

    /** Stops this instance from any thread. Queued calls are discarded. */
    fun shutdown() {
        runCatching { lifecycle?.unregister() }
        KillSwitch.removeListener(onKillSwitch)
        worker.stop()
    }

    fun awaitBooted(timeoutMillis: Long): Boolean = booted.await(timeoutMillis, TimeUnit.MILLISECONDS)

    fun awaitStopped(timeoutMillis: Long): Boolean = worker.awaitStopped(timeoutMillis)

    private fun dispatch(command: Command) {
        core?.handle(command)
        if (command === Command.OptOut) unhandledOptOuts.decrementAndGet()
    }

    private fun boot() {
        val clock = System::currentTimeMillis
        val database = PathDatabase(context).also { database = it }
        val network = NetworkMonitor(context, onAvailable = { submit(Command.NetworkAvailable) }).also { network = it }
        val android = AndroidContext(context, network)
        val device = android.deviceInfo()
        val uuid = Uuid7()
        val target = UploadTarget(config.endpoint.trimEnd('/'), config.writeKey, "$SDK_NAME/${BuildConfig.SDK_VERSION}")
        val transport = UrlConnectionTransport()
        val scheduler = UploadScheduler(UploadScheduler.newExecutor(), FLUSH_INTERVAL_MILLIS).also { scheduler = it }
        val events = EventStore(database)
        val parts =
            CoreParts(
                database = database,
                events = events,
                uploader =
                    BatchUploader(
                        events,
                        InflightBatch(database),
                        transport,
                        target,
                        uuid,
                        Backoff(Random()),
                        clock,
                    ),
                config =
                    ConfigFetcher(
                        database,
                        transport,
                        target,
                        device.appVersion,
                        SDK_NAME,
                        BuildConfig.SDK_VERSION,
                    ),
                scheduler = scheduler,
                device = device,
                dynamicContext = android::dynamic,
                isNetworkConnected = { network.isConnected },
                uuid = uuid,
                clock = clock,
                sdkName = SDK_NAME,
                sdkVersion = BuildConfig.SDK_VERSION,
                flushAtEvents = FLUSH_AT_EVENTS,
                optOutMarker = OptOutMarker.at(context),
            )
        core = Core(parts).also(Core::start)
        network.start()
        booted.countDown()
        PathLog.debug("Path started")
    }

    /** Runs on the worker thread after its loop ends, whatever ended it. */
    private fun release() {
        if (unhandledOptOuts.get() > 0) database?.let(::forceOptOut)
        runCatching { network?.stop() }
        scheduler?.let { uploads ->
            uploads.shutdown()
            // The upload thread may be mid-request; close the database only once it is done.
            if (!uploads.awaitTermination(UPLOAD_STOP_TIMEOUT_MILLIS)) return
        }
        runCatching { database?.close() }
    }

    /** The marker first, then whatever the database still accepts. Never throws. */
    private fun forceOptOut(database: PathDatabase) {
        runCatching {
            OptOutMarker.at(context).set(true)
            val state = StateStore(database)
            state.write(state.optInEntry(false))
            EventStore(database).clear()
            InflightBatch(database).clear()
            PathLog.debug("Opted out after the SDK stopped")
        }
    }

    companion object {
        const val SDK_NAME = "path-android"
        private const val WORKER_NAME = "path-core"
        private const val OPT_OUT_THREAD_NAME = "path-opt-out"
        private const val QUEUE_CAPACITY = 5_000
        private const val FLUSH_AT_EVENTS = 50
        private const val FLUSH_INTERVAL_MILLIS = 15_000L
        private const val UPLOAD_STOP_TIMEOUT_MILLIS = 30_000L
    }
}
