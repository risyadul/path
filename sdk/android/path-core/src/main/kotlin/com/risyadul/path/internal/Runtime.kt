package com.risyadul.path.internal

import android.app.Application
import android.content.Context
import com.risyadul.path.BuildConfig
import com.risyadul.path.PathConfig
import com.risyadul.path.internal.capture.ReplayBridge
import com.risyadul.path.internal.config.ConfigFetcher
import com.risyadul.path.internal.event.DeviceInfo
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
import java.util.Random
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong

/**
 * Process-wide SDK instance. Construction and [start] are cheap enough for the main thread: they
 * allocate the worker, register the activity callbacks and start the worker thread. Everything
 * else is built on the worker in [boot].
 *
 * [shutdown] (also run when the kill switch trips) unregisters the activity callbacks and stops
 * the worker; the worker then unregisters the network callback, stops the upload thread and
 * closes the database.
 *
 * A database that cannot be opened for a reason other than corruption keeps its files and leaves
 * the SDK idle: calls wait in memory (up to [holdCapacity], then they are dropped and counted)
 * and the open is retried on the next app foreground, without tripping the kill switch.
 *
 * Opt-out outlives the worker: an opt-out the worker never handled is applied when it stops, and
 * one made after the kill switch tripped runs on a short-lived background thread.
 */
@Suppress("TooManyFunctions") // Lifecycle, hand-off and storage-recovery steps.
internal class Runtime(
    private val context: Context,
    private val config: PathConfig,
    private val holdCapacity: Int = HOLD_CAPACITY,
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
    private var optOutMarker: OptOutMarker? = null
    private val held = ArrayDeque<Command>()

    @Volatile
    private var isMarkedOptedOut = false

    /** Calls dropped because storage could not be opened and the hold limit was reached. */
    val droppedWhileStorageUnavailable = AtomicLong()

    /** Calls queued for the worker but not yet handled. */
    val backlog: Int get() = worker.backlog

    val isDatabaseOpen: Boolean get() = database?.isClosed == false

    /**
     * See [com.risyadul.path.internal.capture.PathCapture.isRecording]; while booting or waiting
     * for storage it is true unless the opt-out marker is present.
     */
    val isRecording: Boolean get() = core?.isRecording ?: !isMarkedOptedOut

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
        if (isOptingOutAfterKillSwitch.compareAndSet(false, true)) StoppedOptOut.applyInBackground(context)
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
        val current = core
        if (current == null) hold(command) else checkNotNull(database).noticingCorruption { current.handle(command) }
        if (command === Command.OptOut) unhandledOptOuts.decrementAndGet()
    }

    /** Keeps a call made while storage is unavailable; a foreground retries the open. */
    private fun hold(command: Command) {
        if (command === Command.OptOut) {
            // Consent must not wait for storage.
            optOutMarker?.set(true)
            isMarkedOptedOut = true
        }
        if (command === Command.NetworkAvailable) return
        if (held.size < holdCapacity) {
            held.addLast(command)
        } else {
            droppedWhileStorageUnavailable.incrementAndGet()
            PathLog.debug("Storage unavailable and hold limit reached; call dropped")
        }
        if (command is Command.Foreground && command.isForeground) openStorage()
    }

    private fun boot() {
        // Before anything else, so consent holds even if storage never opens.
        val marker = OptOutMarker.at(context).also { optOutMarker = it }
        isMarkedOptedOut = marker.isPresent
        database = PathDatabase(context)
        openStorage()
    }

    /** Starts the core once the database opens, then replays the calls held meanwhile. */
    private fun openStorage() {
        val database = checkNotNull(database)
        if (!database.open()) {
            PathLog.debug("Storage unavailable; retrying on the next foreground")
            return
        }
        database.noticingCorruption {
            val core = startCore(database)
            while (held.isNotEmpty()) core.handle(held.removeFirst())
        }
    }

    private fun startCore(database: PathDatabase): Core {
        val clock = System::currentTimeMillis
        val network = NetworkMonitor(context, onAvailable = { submit(Command.NetworkAvailable) }).also { network = it }
        val android = AndroidContext(context, network)
        val device = android.deviceInfo()
        val uuid = Uuid7()
        val target = UploadTarget(config.endpoint.trimEnd('/'), config.writeKey, "$SDK_NAME/${BuildConfig.SDK_VERSION}")
        val transport = UrlConnectionTransport()
        attachReplay(target, device, network)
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
                optOutMarker = checkNotNull(optOutMarker),
            )
        val core = Core(parts).also(Core::start)
        this.core = core
        network.start()
        booted.countDown()
        PathLog.debug("Path started")
        return core
    }

    /** Runs on the worker thread after its loop ends, whatever ended it. */
    private fun release() {
        if (unhandledOptOuts.get() > 0) database?.let { StoppedOptOut.apply(context, it) }
        runCatching { network?.stop() }
        scheduler?.let { uploads ->
            uploads.shutdown()
            // The upload thread may be mid-request; close the database only once it is done.
            if (!uploads.awaitTermination(UPLOAD_STOP_TIMEOUT_MILLIS)) return
        }
        runCatching { database?.close() }
    }

    private fun attachReplay(
        target: UploadTarget,
        device: DeviceInfo,
        network: NetworkMonitor,
    ) {
        ReplayBridge.attach(
            ReplayBridge.Target(target.endpoint, target.writeKey, target.userAgent),
            ReplayBridge.Device(
                device.appVersion,
                device.appBuild,
                device.osVersion,
                device.model,
                SDK_NAME,
                BuildConfig.SDK_VERSION,
            ),
        ) { network.type }
    }

    companion object {
        const val SDK_NAME = "path-android"
        private const val WORKER_NAME = "path-core"
        private const val QUEUE_CAPACITY = 5_000
        private const val HOLD_CAPACITY = 1_000
        private const val FLUSH_AT_EVENTS = 50
        private const val FLUSH_INTERVAL_MILLIS = 15_000L
        private const val UPLOAD_STOP_TIMEOUT_MILLIS = 30_000L
    }
}
