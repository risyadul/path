package com.risyadul.path.replay.internal.capture

import android.graphics.Bitmap
import android.graphics.Rect
import android.os.Build
import android.os.Handler
import android.os.Process
import android.view.PixelCopy
import android.view.View
import android.view.Window
import androidx.annotation.MainThread
import androidx.annotation.RequiresApi
import com.risyadul.path.internal.KillSwitch
import java.util.WeakHashMap

/** Copies a window's pixels into a bitmap asynchronously. */
internal fun interface PixelCopier {
    /** True when the request leaves the main thread, so windows closing must not be copied. */
    val isRequestedOffMain: Boolean get() = false

    /**
     * Copies [source] (window coordinates, the size the mask walk saw) of [window] into [bitmap].
     * [isWanted] is asked right before the platform request; false skips it and reports a failed
     * copy. [onRequested] runs on the requesting thread as soon as the platform request returns:
     * below API 34 that is when the readback has finished. Returns false when the request could
     * not be made; [onDone] then never runs.
     */
    @Suppress("LongParameterList") // One request, its two hooks and its result callback.
    fun copy(
        window: Window,
        source: Rect,
        bitmap: Bitmap,
        isWanted: () -> Boolean,
        onRequested: () -> Unit,
        onDone: (isSuccess: Boolean) -> Unit,
    ): Boolean
}

/**
 * Windows whose surface the main thread is about to release.
 *
 * Below API 34 the copy is requested on the replay thread, and PixelCopy checks that the surface
 * is valid before native code takes its own reference to it; a surface released on main in
 * between is a native crash no Kotlin code can catch. Main marks a window closing under [lock]
 * before its surface can go away (its Activity paused, which also covers that Activity's dialogs,
 * or its decor detached), and the replay thread makes the request under the same lock only for a
 * window that is not closing and whose decor is attached and visible. A window hidden without
 * either event (`Dialog.hide()`) becomes invisible in the traversal before its surface is
 * released, so only the original few-microsecond window inside PixelCopy is left for that case.
 * Main waits on the lock only when a window closes while a readback is in flight.
 */
internal class SurfaceGuard(
    // Read off the main thread: plain field reads, at worst one traversal old.
    private val isShowing: (decor: View) -> Boolean = { decor ->
        decor.isAttachedToWindow && decor.windowVisibility == View.VISIBLE && decor.visibility == View.VISIBLE
    },
) {
    private val lock = Any()
    private val closing = WeakHashMap<Window, Boolean>()

    @MainThread
    fun markClosing(window: Window) {
        synchronized(lock) { closing[window] = true }
    }

    @MainThread
    fun markOpen(window: Window) {
        synchronized(lock) { closing.remove(window) }
    }

    fun isClosing(window: Window): Boolean = synchronized(lock) { closing.containsKey(window) }

    /** Runs [block] while [window] cannot start closing; returns false when it is not open. */
    fun whileOpen(
        window: Window,
        block: () -> Boolean,
    ): Boolean =
        synchronized(lock) {
            val decor = window.peekDecorView()
            if (closing.containsKey(window) || decor == null || !isShowing(decor)) false else block()
        }
}

/**
 * [PixelCopy] of a window, delivered on [handler] (the replay thread). From API 34 the request
 * returns at once and the readback runs elsewhere. On API 28–33 PixelCopy reads the surface back
 * on the calling thread before it returns, so the request is posted to [handler] and made there,
 * under [guard], with the walked [source] rectangle so a window resized meanwhile cannot shift
 * the pixels against the masks. A later request does not weaken masking: any draw after the mask
 * walk makes the frame stale ([CaptureGate.isFresh]) and it is dropped.
 */
@RequiresApi(Build.VERSION_CODES.P)
internal class PlatformPixelCopier(
    private val handler: Handler,
    private val guard: SurfaceGuard,
    private val isRequestAsync: Boolean = Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE,
    private val request: (Window, Rect?, Bitmap, PixelCopy.OnPixelCopyFinishedListener, Handler) -> Unit =
        { window, source, bitmap, listener, target -> PixelCopy.request(window, source, bitmap, listener, target) },
) : PixelCopier {
    override val isRequestedOffMain: Boolean get() = !isRequestAsync

    override fun copy(
        window: Window,
        source: Rect,
        bitmap: Bitmap,
        isWanted: () -> Boolean,
        onRequested: () -> Unit,
        onDone: (isSuccess: Boolean) -> Unit,
    ): Boolean {
        val listener = PixelCopy.OnPixelCopyFinishedListener { result -> onDone(result == PixelCopy.SUCCESS) }
        if (isRequestAsync) {
            // API 34+ copies the whole window (unchanged behaviour); the request returns at once.
            val isRequested = isWanted() && tryRequest(window, null, bitmap, listener)
            if (isRequested) onRequested()
            return isRequested
        }
        return handler.post {
            KillSwitch.guard {
                val isRequested =
                    isWanted() &&
                        guard.whileOpen(window) {
                            // Main may be waiting on the lock: do not hold it at background priority.
                            // A copy of source: PixelCopy offsets the rect by the surface insets in place.
                            withDisplayPriority {
                                tryRequest(window, Rect(source), bitmap, listener).also { if (it) onRequested() }
                            }
                        }
                if (!isRequested) onDone(false)
            }
        }
    }

    private inline fun <T> withDisplayPriority(block: () -> T): T {
        val previous = Process.getThreadPriority(Process.myTid())
        val isRaised = runCatching { Process.setThreadPriority(Process.THREAD_PRIORITY_DISPLAY) }.isSuccess
        try {
            return block()
        } finally {
            if (isRaised) runCatching { Process.setThreadPriority(previous) }
        }
    }

    private fun tryRequest(
        window: Window,
        source: Rect?,
        bitmap: Bitmap,
        listener: PixelCopy.OnPixelCopyFinishedListener,
    ): Boolean =
        try {
            request(window, source, bitmap, listener, handler)
            true
        } catch (_: IllegalArgumentException) {
            // The window has no surface yet (or any more).
            false
        }
}
