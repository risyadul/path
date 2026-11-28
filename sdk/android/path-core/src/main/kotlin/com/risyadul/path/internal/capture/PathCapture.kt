package com.risyadul.path.internal.capture

import androidx.annotation.RestrictTo
import com.risyadul.path.internal.Command
import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.Runtime
import java.util.concurrent.atomic.AtomicReference

/** Holds the process-wide runtime created by `Path.init`. */
internal object RuntimeHolder {
    val ref = AtomicReference<Runtime?>()
}

/**
 * Entry point for Path's capture modules (`path-autocapture`, `path-compose`). Every call is safe
 * on the main thread: it is a volatile read or one lock-free enqueue onto the `path-core` worker.
 */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public object PathCapture {
    /**
     * False before `Path.init`, after the kill switch trips, while the user is opted out and while
     * remote config disables capture. Capture modules check it before doing any main-thread work.
     * It is true while the SDK is still starting, so early events are decided by the worker.
     */
    public val isRecording: Boolean
        get() = !KillSwitch.isTripped && RuntimeHolder.ref.get()?.isRecording == true

    /** Queues [payload]; it is built on the worker only if the event will be recorded. */
    public fun submit(
        at: Long,
        payload: CapturePayload,
    ) {
        KillSwitch.guard { RuntimeHolder.ref.get()?.submit(Command.Capture(at, payload)) }
    }

    /** Records a screen view captured at [at] (wall-clock millis), like `Path.screen`. */
    public fun screen(
        at: Long,
        name: String,
    ) {
        KillSwitch.guard { RuntimeHolder.ref.get()?.submit(Command.Screen(at, name, null)) }
    }
}
