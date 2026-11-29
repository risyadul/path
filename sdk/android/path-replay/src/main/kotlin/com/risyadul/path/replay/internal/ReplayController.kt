package com.risyadul.path.replay.internal

import android.os.Handler
import android.os.SystemClock
import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.PathLog
import com.risyadul.path.internal.capture.ReplayBridge
import com.risyadul.path.replay.internal.capture.CaptureGate
import com.risyadul.path.replay.internal.capture.CopiedFrame
import com.risyadul.path.replay.internal.capture.FrameProcessor
import com.risyadul.path.replay.internal.capture.SelfProtection
import com.risyadul.path.replay.internal.config.MaskingRules
import com.risyadul.path.replay.internal.config.Quality
import com.risyadul.path.replay.internal.config.ReplayConfig
import com.risyadul.path.replay.internal.net.ReplayTransport
import com.risyadul.path.replay.internal.net.ReplayUploader
import com.risyadul.path.replay.internal.store.ReplayQueue
import com.risyadul.path.replay.internal.store.ReplayState
import com.risyadul.path.replay.internal.wire.ImageFormat
import com.risyadul.path.replay.internal.wire.ReplayRecord
import java.io.File
import java.util.concurrent.ConcurrentLinkedQueue
import java.util.concurrent.ScheduledExecutorService
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger

/** Main-thread side of capture, driven by the controller. */
internal interface RecorderHooks {
    /** Arm one idle-time capture on the main thread. Called from the replay thread. */
    fun armIdleCapture()

    /** Replay turned on or off (attach/detach frame metrics). Called from the replay thread. */
    fun onActiveChanged(isActive: Boolean)

    /**
     * Whether the draw/layout/scroll listeners should be attached at all: false after replay
     * opt-out or a kill switch, true while replay could record. Called from the replay thread.
     */
    fun setListening(isListening: Boolean)
}

/** Schedules upload work off the replay thread. */
internal interface UploadRunner {
    fun execute(task: () -> Unit)

    fun schedule(
        delayMillis: Long,
        task: () -> Unit,
    )
}

/**
 * Replay's state machine on its own background thread ([handler]): consent, remote config,
 * sticky sampling, network rule, session changes, self-protection and the record stream into
 * [Chunker]. The main thread reads only volatile fields ([isActive], [quality], [rules]) and
 * hands touches over through a bounded lock-free queue.
 */
@Suppress("TooManyFunctions", "LongParameterList")
internal class ReplayController(
    directory: File,
    private val host: ReplayHost,
    private val handler: Handler,
    private val uploads: UploadRunner,
    transport: ReplayTransport,
    val stats: ReplayStats = ReplayStats(),
    private val clock: () -> Long = System::currentTimeMillis,
    private val uptime: () -> Long = SystemClock::uptimeMillis,
    private val isSupported: Boolean = true,
) {
    val gate = CaptureGate()
    val protection = SelfProtection(::onSelfDisabled)

    @Volatile
    var isActive: Boolean = false
        private set

    @Volatile
    var quality: Quality = Quality.LOW
        private set

    @Volatile
    var rules: MaskingRules = MaskingRules.EMPTY
        private set

    @Volatile
    var hooks: RecorderHooks? = null

    @Volatile
    var isOptedIn: Boolean = false
        private set

    private val state = ReplayState(directory)
    val queue = ReplayQueue(File(directory, QUEUE_DIR))
    private val processor = FrameProcessor()
    private val uploader = ReplayUploader(queue, transport, { host.target }, stats, clock)
    private val chunker = Chunker(queue, state, { host.context }, stats, ::requestUpload, onDiskError = ::onDiskError)
    private val touches = ConcurrentLinkedQueue<ReplayRecord.Touch>()
    private val touchCount = AtomicInteger()
    private val uploadQueued = AtomicBoolean()

    @Volatile
    private var config: ReplayConfig = ReplayConfig.DISABLED
    private var pendingConsent: Boolean? = null
    private var isBooted = false
    private var isForeground = false
    private var session: ReplaySession? = null
    private var isSampled = false

    /** Replay cost too much on this device: off for the process (and on disk for this build, 7 days). */
    private var isOverBudget = false

    /** A session whose replay hit a disk error (full or broken storage); off until the next session. */
    private var diskErrorSessionId: String? = null
    private var lastWasSecure = false
    private var wasUploadAllowed = false
    private var isListening: Boolean? = null
    private val tick = Runnable { guarded(::onTick) }

    val bridgeListener: ReplayBridge.Listener =
        object : ReplayBridge.Listener {
            override fun onEvent(event: ReplayBridge.RecordedEvent) {
                post { onRecordedEvent(event) }
            }

            override fun onConfig(body: String) {
                post { applyConfig(body) }
            }

            override fun onIdentityCleared() {
                post(::onIdentityCleared)
            }
        }

    fun start(initialConfig: String?) {
        post {
            isOptedIn = pendingConsent ?: state.isOptedIn()
            pendingConsent?.let(state::setOptedIn)
            pendingConsent = null
            isBooted = true
            state.budgetVerdict(host.context.appBuild, clock())?.let { reason ->
                isOverBudget = true
                stats.disabledReason = reason
                PathLog.debug("Replay off for this app build: $reason")
            }
            initialConfig?.let(::applyConfig)
            reevaluate()
            requestUpload()
        }
    }

    /** Replay consent; persisted. Opting out deletes everything replay stored. Any thread. */
    fun setConsent(value: Boolean) {
        post {
            if (!isBooted) {
                pendingConsent = value
                return@post
            }
            isOptedIn = value
            state.setOptedIn(value)
            if (!value) {
                chunker.discard()
                chunker.endSession()
                touches.clear()
                touchCount.set(0)
                queue.clear()
            }
            reevaluate()
            requestUpload()
        }
    }

    /** App foreground/background from the recorder's lifecycle callbacks. Any thread. */
    fun onForeground(value: Boolean) {
        post {
            isForeground = value
            if (!value) {
                drainTouches()
                chunker.close()
                requestUpload()
            }
            reevaluate()
        }
    }

    /** Main thread: one lock-free enqueue, dropped when the queue is full. */
    fun offerTouch(touch: ReplayRecord.Touch) {
        if (touchCount.incrementAndGet() > MAX_PENDING_TOUCHES) {
            touchCount.decrementAndGet()
            return
        }
        touches.offer(touch)
    }

    /** Main thread: the window is FLAG_SECURE; record a placeholder instead of pixels. */
    fun onSecureWindow(
        atMs: Long,
        viewport: ReplayRecord.Viewport,
    ) {
        post {
            if (!isActive || lastWasSecure) return@post
            lastWasSecure = true
            stats.securePlaceholders.incrementAndGet()
            chunker.add(viewport)
            chunker.add(ReplayRecord.Frame(atMs, EMPTY, ImageFormat.UNSPECIFIED, 0, 0, 0f))
        }
    }

    /** Replay thread (PixelCopy callback): mask, encode and record one frame. */
    fun onCopied(
        frame: CopiedFrame,
        viewport: ReplayRecord.Viewport,
    ) {
        if (!isActive) return
        val record = processor.process(frame)
        if (record == null) {
            stats.framesUnchanged.incrementAndGet()
            return
        }
        stats.framesCaptured.incrementAndGet()
        lastWasSecure = false
        chunker.add(viewport)
        chunker.add(record)
    }

    fun post(task: () -> Unit) {
        handler.post { guarded(task) }
    }

    private fun guarded(task: () -> Unit) {
        KillSwitch.guard(task)
    }

    private fun onTick() {
        reevaluate()
        drainTouches()
        chunker.closeIfOlderThan(clock())
        if (isActive && gate.shouldArm(uptime())) hooks?.armIdleCapture()
        scheduleTick()
    }

    private fun scheduleTick() {
        handler.removeCallbacks(tick)
        if (!isForeground || !isBooted || host.isKilled) return
        handler.postDelayed(tick, if (isActive) gate.minIntervalMillis else IDLE_TICK_MILLIS)
    }

    private fun onRecordedEvent(event: ReplayBridge.RecordedEvent) {
        val next = ReplaySession(event.sessionId, event.anonymousId, event.userId)
        if (next.sessionId != session?.sessionId) {
            chunker.endSession()
            processor.resetDedup()
            lastWasSecure = false
            diskErrorSessionId = null
            isSampled = Sampling.isSampled(next.sessionId, config.sampleRate)
        }
        session = next
        reevaluate()
        if (!isActive) return
        chunker.startSession(next)
        if (event.type == SCREEN_TYPE) chunker.add(ReplayRecord.Screen(event.at, event.screenName, event.screenSeq))
        chunker.add(ReplayRecord.Event(event.at, event.eventId, event.name, event.type))
    }

    private fun applyConfig(body: String) {
        val parsed = ReplayConfig.parse(body) ?: return
        config = parsed
        rules = parsed.rules
        if (parsed.rules.fallbackCount > 0) {
            stats.maskingRuleFallback.addAndGet(parsed.rules.fallbackCount.toLong())
            PathLog.debug("Replay masking rules: ${parsed.rules.fallbackCount} mask-all fallback(s)")
        }
        gate.minIntervalMillis = MILLIS_PER_SECOND / parsed.maxFps
        session?.let { isSampled = Sampling.isSampled(it.sessionId, parsed.sampleRate) }
        if (isBooted) reevaluate()
    }

    private fun onIdentityCleared() {
        chunker.endSession()
        session = null
        if (!host.isRecording) {
            chunker.discard()
            queue.clear()
        }
        reevaluate()
    }

    /** Chunker callback (replay thread): drop what is pending and stop until the next session. */
    private fun onDiskError() {
        diskErrorSessionId = session?.sessionId ?: chunker.currentSessionId
        chunker.discard()
        stats.disabledReason = REASON_DISK_ERROR
        // The chunker may be closing inside reevaluate(); re-check once it has returned.
        post(::reevaluate)
    }

    private fun onSelfDisabled(reason: String) {
        post {
            isOverBudget = true
            stats.sessionsDisabled.incrementAndGet()
            stats.disabledReason = reason
            PathLog.debug("Replay disabled for this app build: $reason")
            state.saveBudgetVerdict(host.context.appBuild, reason, clock())
            reevaluate()
        }
    }

    private fun reevaluate() {
        if (!isBooted) return
        val current = session
        val verdict =
            ReplayGate.evaluate(
                GateInputs(
                    isSupported = isSupported,
                    isOptedIn = isOptedIn,
                    isRecording = host.isRecording,
                    isKilled = host.isKilled,
                    config = config,
                    isSampled = isSampled,
                    networkType = host.networkType,
                    isForeground = isForeground,
                    isOverBudget = isOverBudget,
                    isSessionDisabled = current != null && current.sessionId == diskErrorSessionId,
                    hasSession = current != null,
                ),
            )
        quality = verdict.quality
        val shouldListen = isOptedIn && !host.isKilled && !config.killSwitch
        if (shouldListen != isListening) {
            isListening = shouldListen
            hooks?.setListening(shouldListen)
        }
        if (verdict.isActive != isActive) {
            isActive = verdict.isActive
            PathLog.debug("Replay ${if (isActive) "on" else "off: ${verdict.reason}"}")
            if (isActive) {
                current?.let(chunker::startSession)
                processor.resetDedup()
            } else {
                drainTouches()
                chunker.close()
            }
            hooks?.onActiveChanged(isActive)
        }
        val uploadAllowed = isUploadAllowed()
        if (uploadAllowed && !wasUploadAllowed) requestUpload()
        wasUploadAllowed = uploadAllowed
        scheduleTick()
    }

    private fun drainTouches() {
        while (true) {
            val touch = touches.poll() ?: break
            touchCount.decrementAndGet()
            if (isActive) chunker.add(touch)
        }
    }

    private fun isUploadAllowed(): Boolean =
        isBooted && ReplayGate.isUploadAllowed(isOptedIn, host.isRecording, host.isKilled, config, host.networkType)

    private fun requestUpload() {
        if (!uploadQueued.compareAndSet(false, true)) return
        uploads.execute {
            uploadQueued.set(false)
            KillSwitch.guard {
                val delay = uploader.flush(::isUploadAllowed)
                when {
                    delay == null -> Unit
                    delay <= 0L -> requestUpload()
                    else -> uploads.schedule(delay, ::requestUpload)
                }
            }
        }
    }

    companion object {
        const val QUEUE_DIR = "queue"
        const val MAX_PENDING_TOUCHES = 1_000
        private const val IDLE_TICK_MILLIS = 5_000L
        private const val MILLIS_PER_SECOND = 1_000L
        private const val SCREEN_TYPE = "screen"
        private const val REASON_DISK_ERROR = "disk_error"
        private val EMPTY = ByteArray(0)

        /** Runs upload work on a single background thread. */
        fun uploadRunner(executor: ScheduledExecutorService): UploadRunner =
            object : UploadRunner {
                override fun execute(task: () -> Unit) {
                    executor.execute { KillSwitch.guard(task) }
                }

                override fun schedule(
                    delayMillis: Long,
                    task: () -> Unit,
                ) {
                    executor.schedule({ KillSwitch.guard(task) }, delayMillis, TimeUnit.MILLISECONDS)
                }
            }
    }
}
