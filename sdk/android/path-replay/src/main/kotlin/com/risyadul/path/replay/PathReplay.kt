package com.risyadul.path.replay

import android.app.Application
import android.os.Build
import android.os.Handler
import android.os.HandlerThread
import android.os.Process
import androidx.annotation.MainThread
import androidx.annotation.RestrictTo
import com.risyadul.path.autocapture.PathWindows
import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.MainThreadBudget
import com.risyadul.path.internal.capture.ReplayBridge
import com.risyadul.path.replay.internal.CoreReplayHost
import com.risyadul.path.replay.internal.ReplayController
import com.risyadul.path.replay.internal.capture.CustomDrawnClasses
import com.risyadul.path.replay.internal.capture.FrameMonitor
import com.risyadul.path.replay.internal.capture.MaskCollector
import com.risyadul.path.replay.internal.capture.MaskTags
import com.risyadul.path.replay.internal.capture.PlatformPixelCopier
import com.risyadul.path.replay.internal.capture.ReplayRecorder
import com.risyadul.path.replay.internal.capture.SurfaceGuard
import com.risyadul.path.replay.internal.net.UrlConnectionReplayTransport
import java.io.File
import java.util.concurrent.ScheduledThreadPoolExecutor
import com.risyadul.path.autocapture.R as AutocaptureR

/**
 * Session replay: masked screenshots of the app window, a touch trail, screen changes and event
 * markers, uploaded as protobuf chunks to `POST /v1/replay`.
 *
 * Call [install] once in `Application.onCreate`, after `Path.init` (and `PathAutocapture.install`
 * for dialog windows and touches). Replay records only when all of these hold: the user gave
 * replay consent ([optIn], separate from analytics consent, default off, persisted), analytics is
 * recording, remote config enables replay and samples this session, the network rule allows it
 * (Wi-Fi unless cellular is allowed) and the kill switch is off. Replay needs API 28+: on API 23–27
 * [install] does nothing and [stats] reports `unsupported_api` (before API 28 a window PixelCopy
 * includes the surface insets of dialogs, so pixels would not line up with the masks). On API
 * 28–33 PixelCopy reads pixels back on the calling thread, so the copy is requested from the
 * replay thread there.
 *
 * Main-thread cost: draw listeners only bump a counter; a capture runs only when the window
 * changed and the main thread is idle, at most `max_fps` times a second, skips when the last frame
 * was slow or the SDK's 5% main-thread budget is spent, walks the view tree once within 8 ms
 * (aborting and skipping past it; [PathReplayOptions] raises this for test builds) and leaves pixel
 * copy, masking, encoding, storage and upload to background threads. Replay turns itself off if
 * its own work costs more than that three times within a minute, and stays off for this app
 * version for 7 days so later sessions do not pay for the same verdict again.
 *
 * Text, inputs, images, WebViews, video surfaces and Compose roots are masked on the device by
 * default. Use `View.pathUnmask()` to show safe content and `View.pathMask()` to hide more.
 */
public object PathReplay {
    @Volatile
    private var controller: ReplayController? = null

    @Volatile
    private var pendingConsent: Boolean? = null

    @Volatile
    private var isUnsupportedApi = false

    /**
     * Starts replay once per process; later calls are ignored. Main thread, a few allocations.
     * [options] are for internal test builds only; leave the default in builds that reach users.
     */
    @JvmStatic
    @JvmOverloads
    @MainThread
    public fun install(
        application: Application,
        options: PathReplayOptions = PathReplayOptions(),
    ) {
        KillSwitch.guard {
            if (controller != null) return
            if (Build.VERSION.SDK_INT < MIN_API) {
                isUnsupportedApi = true
                return
            }
            if (options.mainThreadBudgetPercent != PathReplayOptions.DEFAULT_MAIN_THREAD_BUDGET_PERCENT) {
                MainThreadBudget.shared.setMaxWindowPercent(options.mainThreadBudgetPercent.toDouble())
            }
            val thread = HandlerThread(THREAD_NAME, Process.THREAD_PRIORITY_BACKGROUND).apply { start() }
            val handler = Handler(thread.looper)
            val uploads =
                ScheduledThreadPoolExecutor(1) { runnable ->
                    Thread(
                        {
                            Process.setThreadPriority(Process.THREAD_PRIORITY_BACKGROUND)
                            runnable.run()
                        },
                        UPLOAD_THREAD_NAME,
                    ).apply { isDaemon = true }
                }.apply { removeOnCancelPolicy = true }
            val directory = File(application.noBackupFilesDir, DIRECTORY)
            val created =
                ReplayController(
                    directory = directory,
                    host = CoreReplayHost,
                    handler = handler,
                    uploads = ReplayController.uploadRunner(uploads),
                    transport = UrlConnectionReplayTransport(),
                )
            val monitor = FrameMonitor(handler)
            val surfaceGuard = SurfaceGuard()
            val recorder =
                ReplayRecorder(
                    controller = created,
                    collector =
                        MaskCollector(
                            MaskTags(AutocaptureR.id.path_mask, R.id.path_unmask),
                            customDrawn = CustomDrawnClasses { task -> handler.post(task) },
                        ),
                    copier = PlatformPixelCopier(handler, surfaceGuard),
                    surfaceGuard = surfaceGuard,
                    frameMonitor = monitor,
                    pathIdTagKey = AutocaptureR.id.path_element_id,
                    maxCaptureNanos = options.maxCaptureMillis * NANOS_PER_MILLI,
                )
            created.hooks = recorder
            controller = created
            pendingConsent?.let(created::setConsent)
            pendingConsent = null
            application.registerActivityLifecycleCallbacks(recorder)
            PathWindows.addObserver(recorder)
            ReplayBridge.setListener(created.bridgeListener)
            created.start(ReplayBridge.configBody)
        }
    }

    /** Gives replay consent. Persisted; works before [install]. Any thread. */
    @JvmStatic
    public fun optIn() {
        setConsent(true)
    }

    /** Withdraws replay consent and deletes replay data waiting on the device. Persisted. Any thread. */
    @JvmStatic
    public fun optOut() {
        setConsent(false)
    }

    /** Diagnostic counters (frames, skips, chunks, self-disable reason) for benchmarks and tests. */
    @RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
    public fun stats(): Map<String, Long> =
        controller?.stats?.snapshot() ?: if (isUnsupportedApi) mapOf(UNSUPPORTED_API to 1L) else emptyMap()

    /** Main-thread nanoseconds of recent captures. Main thread only. */
    @RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
    public fun captureNanos(): LongArray = controller?.stats?.mainThreadNanos() ?: LongArray(0)

    private fun setConsent(value: Boolean) {
        KillSwitch.guard {
            val current = controller
            if (current == null) pendingConsent = value else current.setConsent(value)
        }
    }

    /** Window PixelCopy that crops surface insets; below API 34 the copy is requested off main. */
    private const val MIN_API = Build.VERSION_CODES.P
    private const val UNSUPPORTED_API = "unsupported_api"
    private const val THREAD_NAME = "path-replay"
    private const val UPLOAD_THREAD_NAME = "path-replay-upload"
    private const val DIRECTORY = "path-replay"
    private const val NANOS_PER_MILLI = 1_000_000L
}
