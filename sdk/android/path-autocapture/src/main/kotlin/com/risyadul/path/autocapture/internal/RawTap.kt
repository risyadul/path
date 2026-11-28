package com.risyadul.path.autocapture.internal

import android.content.res.Resources
import android.view.View
import androidx.annotation.RestrictTo
import com.risyadul.path.internal.capture.Interaction

/**
 * One element node as read on the main thread: only field reads and bounded string copies.
 * Names are resolved later on the worker: [type] to a simple class name and [resId] to a
 * resource entry name. [name] and [resName] are used instead when a resolver already has strings.
 */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
@Suppress("LongParameterList") // Plain immutable snapshot.
public class CapturedNode(
    public val type: Class<*>?,
    public val name: String?,
    public val resId: Int,
    public val resName: String?,
    public val label: String?,
    public val text: String?,
    public val index: Int,
)

/**
 * Resolves taps inside views that hold their own element tree, such as Compose roots.
 * Called on the main thread with the deepest hit [view] and the point in its local pixels.
 */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public fun interface TapTargetResolver {
    /** Returns null when [view] is not handled by this resolver. Must be O(depth) and cheap. */
    public fun resolve(
        view: View,
        x: Float,
        y: Float,
        interaction: Interaction,
    ): ResolvedTarget?
}

/**
 * The target inside a resolver's view. [nodes] holds the target first and its ancestors up to,
 * but not including, the resolver's view; text and labels must already respect masking.
 * Bounds are in the resolver view's local pixels.
 */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
@Suppress("LongParameterList") // Plain immutable snapshot.
public class ResolvedTarget(
    public val nodes: List<CapturedNode>,
    public val isClickable: Boolean,
    public val pathId: String?,
    public val left: Float,
    public val top: Float,
    public val width: Float,
    public val height: Float,
)

/** Immutable snapshot of one tap, handed from the main thread to the worker. */
@Suppress("LongParameterList") // Plain immutable snapshot.
internal class RawTap(
    val at: Long,
    val uptime: Long,
    val interaction: Interaction,
    val density: Float,
    val windowX: Float,
    val windowY: Float,
    /** Target first, then ancestors up to the window's root view (which is last). */
    val nodes: List<CapturedNode>,
    /** Number of leading [nodes] that come from a [TapTargetResolver]. */
    val resolvedCount: Int,
    val pathId: String?,
    val targetLeft: Float,
    val targetTop: Float,
    val targetWidth: Float,
    val targetHeight: Float,
    val isDead: Boolean,
    val resources: Resources?,
)
