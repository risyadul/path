package com.risyadul.path.replay.internal.capture

import android.graphics.Canvas
import com.risyadul.path.internal.KillSwitch
import java.util.Collections
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executor

/**
 * Whether a view class draws its own content: an app or third-party class in its hierarchy that
 * declares `onDraw` or `dispatchDraw`. Finding out takes reflection (about 0.7 ms per class on a
 * low-end phone), so with an [executor] it runs there: [lookup] returns null until the answer is
 * known and the walk masks the view meanwhile. Without one it is answered at once. Thread-safe.
 */
internal class CustomDrawnClasses(
    private val executor: Executor? = null,
) {
    private val resolved = ConcurrentHashMap<Class<*>, Boolean>()
    private val queued: MutableSet<Class<*>> = Collections.newSetFromMap(ConcurrentHashMap())

    /** True or false once known; null while it is being worked out on [executor]. */
    fun lookup(type: Class<*>): Boolean? = resolved[type] ?: lookUpNew(type)

    private fun lookUpNew(type: Class<*>): Boolean? {
        val background = executor
        // Framework widgets need no reflection: their drawing is handled by kind.
        if (background == null || isFramework(type.name)) return resolve(type)
        if (queued.add(type)) background.execute { KillSwitch.guard { resolve(type) } }
        return null
    }

    private fun resolve(type: Class<*>): Boolean = isCustomDrawn(type).also { resolved[type] = it }

    private fun isCustomDrawn(type: Class<*>): Boolean {
        var current: Class<*>? = type
        while (current != null && !isFramework(current.name)) {
            if (declaresDraw(current, ON_DRAW) || declaresDraw(current, DISPATCH_DRAW)) return true
            current = current.superclass
        }
        return false
    }

    private fun isFramework(name: String): Boolean = FRAMEWORK_PACKAGES.any(name::startsWith)

    /** A class whose methods cannot be inspected is treated as drawing its own content. */
    @Suppress("SwallowedException") // A missing method is the expected "does not draw" answer.
    private fun declaresDraw(
        type: Class<*>,
        name: String,
    ): Boolean =
        try {
            type.getDeclaredMethod(name, Canvas::class.java)
            true
        } catch (_: NoSuchMethodException) {
            false
        } catch (_: LinkageError) {
            true
        } catch (_: SecurityException) {
            true
        }

    private companion object {
        const val ON_DRAW = "onDraw"
        const val DISPATCH_DRAW = "dispatchDraw"

        /** Known widgets: their drawing is handled by kind (text, image, opaque) or draws no content. */
        val FRAMEWORK_PACKAGES = arrayOf("android.", "androidx.", "com.android.", "com.google.android.material.")
    }
}
