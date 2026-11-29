package com.risyadul.path.compose.internal

import android.view.View
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.node.RootForTest
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsConfiguration
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import com.risyadul.path.autocapture.internal.CapturedNode
import com.risyadul.path.autocapture.internal.ResolvedTarget
import com.risyadul.path.autocapture.internal.TapTargetResolver
import com.risyadul.path.compose.PathSemantics
import com.risyadul.path.internal.capture.Interaction

/**
 * Resolves taps inside a Compose root with public semantics APIs only. It walks one branch of the
 * unmerged semantics tree under the point (O(depth × siblings), no subtree walks). The target is
 * the deepest node with a click action (or long-click action for long presses), else the deepest
 * node (dead tap). Every node reports only its own text, content description and role, never its
 * children's, matching the View rule "no child text": a button is named by its role and its own
 * label, not by the digits drawn inside it.
 */
internal class ComposeTapResolver : TapTargetResolver {
    override fun resolve(
        view: View,
        x: Float,
        y: Float,
        interaction: Interaction,
    ): ResolvedTarget? {
        val root = view as? RootForTest ?: return null
        val point = Offset(x, y)
        val chain = ArrayList<SemanticsNode>(INITIAL_DEPTH)
        val indices = ArrayList<Int>(INITIAL_DEPTH)
        var node: SemanticsNode? = root.semanticsOwner.unmergedRootSemanticsNode
        var index = 0
        while (node != null && chain.size < MAX_DEPTH) {
            chain.add(node)
            indices.add(index)
            val children = node.children
            index = children.indexOfLast { it.boundsInRoot.contains(point) }
            node = children.getOrNull(index)
        }
        val clickable = chain.indexOfLast { it.config.isClickable(interaction) }
        val target = if (clickable >= 0) clickable else chain.lastIndex
        val masked = BooleanArray(target + 1)
        for (i in 0..target) masked[i] = (i > 0 && masked[i - 1]) || chain[i].config.contains(PathSemantics.PathMask)
        val nodes = (target downTo 0).mapIndexed { position, i -> node(chain[i], indices[i], position, masked[i]) }
        val bounds = chain[target].boundsInRoot
        return ResolvedTarget(
            nodes = nodes,
            isClickable = clickable >= 0,
            pathId = (target downTo 0).firstNotNullOfOrNull { chain[it].config.pathId() },
            left = bounds.left,
            top = bounds.top,
            width = bounds.width,
            height = bounds.height,
        )
    }

    private fun node(
        semantics: SemanticsNode,
        index: Int,
        position: Int,
        isMasked: Boolean,
    ): CapturedNode {
        val config = semantics.config
        val role = config.getOrNull(SemanticsProperties.Role)?.toString()
        val name = if (semantics.isRoot) ROOT_NAME else PREFIX + (role ?: NODE_NAME)
        val label =
            if (isMasked || position >= MAX_NODES) {
                null
            } else {
                config.getOrNull(SemanticsProperties.ContentDescription)?.joinToString(SEPARATOR)?.bounded()
            }
        val text = if (isMasked || position >= TEXT_NODES) null else readableText(config)
        return CapturedNode(null, name, View.NO_ID, config.getOrNull(SemanticsProperties.TestTag), label, text, index)
    }

    private fun readableText(config: SemanticsConfiguration): String? {
        val isInput = config.contains(SemanticsProperties.EditableText) || config.contains(SemanticsProperties.Password)
        if (isInput) return null
        return config
            .getOrNull(SemanticsProperties.Text)
            ?.joinToString(SEPARATOR) { it.text }
            ?.bounded()
    }

    private fun SemanticsConfiguration.isClickable(interaction: Interaction): Boolean =
        contains(SemanticsActions.OnClick) ||
            (interaction == Interaction.LONG_PRESS && contains(SemanticsActions.OnLongClick))

    private fun SemanticsConfiguration.pathId(): String? =
        getOrNull(PathSemantics.PathId) ?: getOrNull(SemanticsProperties.TestTag)

    private fun String.bounded(): String? =
        when {
            isEmpty() -> null
            length <= MAX_CHARS -> this
            else -> substring(0, MAX_CHARS)
        }

    private companion object {
        const val INITIAL_DEPTH = 16
        const val MAX_DEPTH = 256
        const val MAX_NODES = 30
        const val TEXT_NODES = 4
        const val MAX_CHARS = 128
        const val PREFIX = "Compose:"
        const val NODE_NAME = "Node"
        const val ROOT_NAME = "Compose:Root"
        const val SEPARATOR = " "
    }
}
