package com.risyadul.path.internal

import android.app.Application
import android.content.Context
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
import com.risyadul.path.internal.store.PathDatabase
import java.util.Random

/**
 * Process-wide SDK instance. Construction and [start] are cheap enough for the main thread: they
 * allocate the worker, register the activity callbacks and start the worker thread. Everything
 * else is built on the worker in [boot].
 */
internal class Runtime(
    private val context: Context,
    private val config: PathConfig,
) {
    private val worker = Worker<Command>(WORKER_NAME, QUEUE_CAPACITY, ::boot, ::dispatch)

    @Volatile
    private var core: Core? = null

    /** See [com.risyadul.path.internal.capture.PathCapture.isRecording]; true while booting. */
    val isRecording: Boolean get() = core?.isRecording ?: true

    fun start() {
        // Registered on the calling (usually main) thread so no activity start is missed while
        // the worker boots; the SDK's own threads never touch this list.
        (context as? Application)?.let { application ->
            AppLifecycle(application) { isForeground ->
                submit(Command.Foreground(System.currentTimeMillis(), isForeground))
            }.register()
        }
        worker.start()
    }

    fun submit(command: Command) {
        if (!worker.offer(command)) PathLog.debug("Command queue full; call dropped")
    }

    private fun dispatch(command: Command) {
        core?.handle(command)
    }

    private fun boot() {
        val clock = System::currentTimeMillis
        val database = PathDatabase(context)
        val network = NetworkMonitor(context, onAvailable = { submit(Command.NetworkAvailable) })
        val android = AndroidContext(context, network)
        val device = android.deviceInfo()
        val uuid = Uuid7()
        val target = UploadTarget(config.endpoint.trimEnd('/'), config.writeKey, "$SDK_NAME/${BuildConfig.SDK_VERSION}")
        val transport = UrlConnectionTransport()
        val scheduler = UploadScheduler(UploadScheduler.newExecutor(), FLUSH_INTERVAL_MILLIS)
        KillSwitch.addListener(scheduler::shutdown)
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
            )
        core = Core(parts).also(Core::start)
        network.start()
        PathLog.debug("Path started")
    }

    companion object {
        const val SDK_NAME = "path-android"
        private const val WORKER_NAME = "path-core"
        private const val QUEUE_CAPACITY = 5_000
        private const val FLUSH_AT_EVENTS = 50
        private const val FLUSH_INTERVAL_MILLIS = 15_000L
    }
}
