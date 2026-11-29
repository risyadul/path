package com.risyadul.path.autocapture.internal

import android.text.InputType
import android.text.method.PasswordTransformationMethod
import android.view.View
import android.widget.AdapterView
import android.widget.EditText
import android.widget.TextView
import androidx.annotation.MainThread
import com.risyadul.path.autocapture.R
import com.risyadul.path.internal.capture.Interaction

/**
 * Main-thread half of tap capture. It hit-tests one branch, picks the nearest clickable ancestor
 * and copies a few fields per ancestor into a [RawTap]. It never visits children of the target,
 * never reads text beyond the first [TEXT_NODES] nodes, and never reads masked or input text.
 * On a FLAG_SECURE window it reads no text or labels at all, so a PIN pad cannot be rebuilt.
 * Strings are cut to [MAX_CHARS] chars here; names, selectors and JSON are built off the main
 * thread by [ElementBuilder].
 */
@MainThread
internal class TapCapturer(
    private val resolvers: () -> List<TapTargetResolver>,
    private val captureDeadTaps: Boolean,
) {
    private val hitTest = ViewHitTest()

    @Suppress("LongParameterList") // One value per field of the tap being captured.
    fun capture(
        root: View,
        x: Float,
        y: Float,
        interaction: Interaction,
        at: Long,
        uptime: Long,
        isSecure: Boolean = false,
    ): RawTap? {
        val path = hitTest.descend(root, x, y)
        val deepest = path.last
        val resolved = resolve(path, deepest, interaction)
        val isResolvedClickable = resolved?.isClickable == true
        val viewTarget = if (isResolvedClickable) -1 else clickableIndex(path, deepest, interaction)
        val isDead = viewTarget < 0 && !isResolvedClickable
        if (isDead && !captureDeadTaps) return null
        val inner = if (viewTarget < 0) resolved else null
        val target = if (viewTarget >= 0) viewTarget else deepest
        val nodes = nodes(path, target, inner, isSecure)
        val view = path.views[target]
        return RawTap(
            at = at,
            uptime = uptime,
            interaction = interaction,
            density = root.resources.displayMetrics.density,
            windowX = x,
            windowY = y,
            nodes = nodes,
            resolvedCount = inner?.nodes?.size ?: 0,
            pathId = inner?.pathId ?: pathId(path, target),
            targetLeft = x - path.localX[target] + (inner?.left ?: 0f),
            targetTop = y - path.localY[target] + (inner?.top ?: 0f),
            targetWidth = inner?.width ?: view.width.toFloat(),
            targetHeight = inner?.height ?: view.height.toFloat(),
            isDead = isDead,
            resources = root.resources,
        )
    }

    private fun resolve(
        path: HitPath,
        deepest: Int,
        interaction: Interaction,
    ): ResolvedTarget? {
        val view = path.views[deepest]
        return resolvers().firstNotNullOfOrNull { resolver ->
            resolver.resolve(view, path.localX[deepest], path.localY[deepest], interaction)
        }
    }

    /** Nearest clickable view at or above [from], or an AdapterView row with an item listener; -1 if none. */
    private fun clickableIndex(
        path: HitPath,
        from: Int,
        interaction: Interaction,
    ): Int =
        (from downTo 0).firstOrNull { i ->
            val view = path.views[i]
            val isClickable = view.isClickable || (interaction == Interaction.LONG_PRESS && view.isLongClickable)
            val parent = if (i > 0) path.views[i - 1] as? AdapterView<*> else null
            (isClickable && view.isEnabled) ||
                (parent != null && parent.isEnabled && parent.hasItemListener(interaction))
        } ?: -1

    /** Resolver nodes (if any), then the target view and its ancestors up to the root. */
    private fun nodes(
        path: HitPath,
        target: Int,
        inner: ResolvedTarget?,
        isSecure: Boolean,
    ): List<CapturedNode> {
        val masked = maskedPrefix(path, target, isSecure)
        val innerNodes = inner?.nodes.orEmpty()
        val nodes = ArrayList<CapturedNode>(target + 1 + innerNodes.size)
        innerNodes.forEach { nodes.add(if (masked[target]) it.withoutText() else it) }
        for (i in target downTo 0) nodes.add(viewNode(path, i, nodes.size, masked[i]))
        return nodes
    }

    /** masked[i] is true when the window is secure or the view at i or an ancestor is marked with pathMask(). */
    private fun maskedPrefix(
        path: HitPath,
        target: Int,
        isSecure: Boolean,
    ): BooleanArray {
        val masked = BooleanArray(target + 1)
        var isMasked = isSecure
        for (i in 0..target) {
            isMasked = isMasked || path.views[i].getTag(R.id.path_mask) == true
            masked[i] = isMasked
        }
        return masked
    }

    private fun viewNode(
        path: HitPath,
        i: Int,
        position: Int,
        isMasked: Boolean,
    ): CapturedNode {
        val view = path.views[i]
        val readsLabel = position < MAX_NODES && !isMasked
        val label = if (readsLabel) view.contentDescription?.bounded() else null
        val text = if (readsLabel && position < TEXT_NODES) readableText(view) else null
        return CapturedNode(view.javaClass, null, view.id, null, label, text, path.indices[i])
    }

    private fun pathId(
        path: HitPath,
        target: Int,
    ): String? = (target downTo 0).firstNotNullOfOrNull { i -> path.views[i].getTag(R.id.path_element_id) as? String }

    companion object {
        const val MAX_NODES = 30
        const val TEXT_NODES = 4

        /** Twice the 64 code-point limit, so the worker can cut exactly without splitting pairs. */
        const val MAX_CHARS = 128
    }
}

private val PASSWORD_TYPES =
    intArrayOf(
        InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD,
        InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD,
        InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_WEB_PASSWORD,
        InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_VARIATION_PASSWORD,
    )

private fun AdapterView<*>.hasItemListener(interaction: Interaction): Boolean =
    onItemClickListener != null || (interaction == Interaction.LONG_PRESS && onItemLongClickListener != null)

/** Text of a plain TextView; never of inputs or password fields. */
private fun readableText(view: View): String? {
    if (view !is TextView || view is EditText) return null
    val variation = view.inputType and (InputType.TYPE_MASK_CLASS or InputType.TYPE_MASK_VARIATION)
    val isPassword = variation in PASSWORD_TYPES || view.transformationMethod is PasswordTransformationMethod
    return if (isPassword) null else view.text?.bounded()
}

private fun CapturedNode.withoutText(): CapturedNode = CapturedNode(type, name, resId, resName, null, null, index)

private fun CharSequence.bounded(): String? =
    when {
        isEmpty() -> null
        length <= TapCapturer.MAX_CHARS -> toString()
        else -> subSequence(0, TapCapturer.MAX_CHARS).toString()
    }
