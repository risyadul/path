package com.risyadul.path.autocapture.internal

import android.annotation.SuppressLint
import android.graphics.Matrix
import android.view.View
import android.view.ViewGroup
import androidx.annotation.MainThread

/** Root-to-leaf chain of views under a point, with each view's index and the point in its pixels. */
internal class HitPath(
    capacity: Int,
) {
    val views = ArrayList<View>(capacity)
    var indices = IntArray(capacity)
        private set
    var localX = FloatArray(capacity)
        private set
    var localY = FloatArray(capacity)
        private set

    val size: Int get() = views.size
    val last: Int get() = views.size - 1

    fun add(
        view: View,
        index: Int,
        x: Float,
        y: Float,
    ) {
        if (views.size == indices.size) {
            indices = indices.copyOf(indices.size * 2)
            localX = localX.copyOf(localX.size * 2)
            localY = localY.copyOf(localY.size * 2)
        }
        val position = views.size
        views.add(view)
        indices[position] = index
        localX[position] = x
        localY[position] = y
    }
}

/**
 * Finds the deepest visible view under a window point by walking one branch from the root:
 * O(depth × siblings), no allocation per level beyond the path, never visiting other subtrees.
 * Children are checked from the top of the drawing order (highest Z, then last added).
 */
@MainThread
internal class ViewHitTest {
    private val inverse = Matrix()
    private val point = FloatArray(2)

    fun descend(
        root: View,
        x: Float,
        y: Float,
    ): HitPath {
        val path = HitPath(INITIAL_DEPTH)
        path.add(root, 0, x, y)
        var group = root as? ViewGroup
        while (group != null && path.size < MAX_DEPTH) {
            val parentX = path.localX[path.last] + group.scrollX
            val parentY = path.localY[path.last] + group.scrollY
            val childIndex = topChildAt(group, parentX, parentY)
            val child = if (childIndex >= 0) group.getChildAt(childIndex) else null
            group =
                if (child != null && toChild(child, parentX, parentY)) {
                    path.add(child, childIndex, point[0], point[1])
                    child as? ViewGroup
                } else {
                    null
                }
        }
        return path
    }

    @SuppressLint("UseKtx") // No androidx.core dependency.
    private fun topChildAt(
        group: ViewGroup,
        x: Float,
        y: Float,
    ): Int {
        var best = -1
        var bestZ = Float.NEGATIVE_INFINITY
        for (i in group.childCount - 1 downTo 0) {
            val child = group.getChildAt(i)
            val isCandidate = child != null && child.visibility == View.VISIBLE && child.z > bestZ
            if (isCandidate && toChild(child, x, y)) {
                best = i
                bestZ = child.z
            }
        }
        return best
    }

    /** Maps a parent-content point into [child]'s pixels in [point]; false when outside it. */
    private fun toChild(
        child: View,
        x: Float,
        y: Float,
    ): Boolean {
        point[0] = x - child.left
        point[1] = y - child.top
        val matrix = child.matrix
        if (!matrix.isIdentity) {
            if (!matrix.invert(inverse)) return false
            inverse.mapPoints(point)
        }
        return point[0] >= 0f && point[1] >= 0f && point[0] < child.width && point[1] < child.height
    }

    private companion object {
        const val INITIAL_DEPTH = 32
        const val MAX_DEPTH = 256
    }
}
