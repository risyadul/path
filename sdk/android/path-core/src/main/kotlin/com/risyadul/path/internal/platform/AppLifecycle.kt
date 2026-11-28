package com.risyadul.path.internal.platform

import android.os.Handler
import android.os.Looper
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.ProcessLifecycleOwner
import com.risyadul.path.internal.KillSwitch

/**
 * Reports app foreground/background from [ProcessLifecycleOwner]. Registration is posted to the
 * main thread from the worker; the callbacks only hand a command to the worker.
 */
internal class AppLifecycle(
    private val onForegroundChanged: (isForeground: Boolean) -> Unit,
) : LifecycleEventObserver {
    fun register() {
        Handler(Looper.getMainLooper()).post {
            KillSwitch.guard { ProcessLifecycleOwner.get().lifecycle.addObserver(this) }
        }
    }

    override fun onStateChanged(
        source: LifecycleOwner,
        event: Lifecycle.Event,
    ) {
        KillSwitch.guard {
            when (event) {
                Lifecycle.Event.ON_START -> onForegroundChanged(true)
                Lifecycle.Event.ON_STOP -> onForegroundChanged(false)
                else -> Unit
            }
        }
    }
}
