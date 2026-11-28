package com.risyadul.path.autocapture.internal

import android.app.Activity
import android.os.Handler
import android.os.Looper
import androidx.annotation.MainThread
import com.risyadul.path.autocapture.PathScreen
import com.risyadul.path.autocapture.PathScreenNamer
import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.capture.PathCapture
import java.util.WeakHashMap

/**
 * Debounces screen candidates: every resume proposes a name and only the last one within
 * [debounceMillis] is recorded, with the time it was proposed. An Activity's resume is followed by
 * its Fragments' resumes and navigation callbacks, so the innermost visible screen wins.
 */
@MainThread
internal class ScreenTracker(
    private val handler: Handler = Handler(Looper.getMainLooper()),
    private val emit: (at: Long, name: String) -> Unit = PathCapture::screen,
    private val clock: () -> Long = System::currentTimeMillis,
    private val debounceMillis: Long = DEBOUNCE_MILLIS,
) {
    private var pendingName: String? = null
    private var pendingAt = 0L
    private val navigationNames = WeakHashMap<Activity, String>()
    private val flush =
        Runnable {
            KillSwitch.guard {
                val name = pendingName ?: return@guard
                pendingName = null
                emit(pendingAt, name)
            }
        }

    fun propose(name: String) {
        if (name.isBlank()) return
        pendingName = name
        pendingAt = clock()
        handler.removeCallbacks(flush)
        handler.postDelayed(flush, debounceMillis)
    }

    /** An Activity resume re-proposes its current navigation destination instead of its own name. */
    fun proposeActivity(
        activity: Activity,
        name: String?,
    ) {
        (navigationNames[activity] ?: name)?.let(::propose)
    }

    fun onNavigation(
        activity: Activity?,
        name: String,
    ) {
        if (activity != null) navigationNames[activity] = name
        propose(name)
    }

    companion object {
        /** Fragment visibility debounce from docs/research (Heap uses 100 ms). */
        const val DEBOUNCE_MILLIS = 100L
    }
}

/** Screen names: `@PathScreen` (read once per class), then the app's namer, then the simple name. */
@MainThread
internal class ScreenNames(
    private val namer: PathScreenNamer?,
) {
    private val annotated = HashMap<Class<*>, String?>()
    private val simpleNames = HashMap<Class<*>, String>()

    fun nameOf(screen: Any): String? {
        val type = screen.javaClass
        val annotation =
            if (annotated.containsKey(type)) {
                annotated[type]
            } else {
                type.getAnnotation(PathScreen::class.java)?.name.also { annotated[type] = it }
            }
        val name =
            annotation
                ?: namer?.nameOf(screen)
                ?: simpleNames.getOrPut(type) { type.simpleName.ifEmpty { type.name.substringAfterLast('.') } }
        return name.ifBlank { null }
    }
}
