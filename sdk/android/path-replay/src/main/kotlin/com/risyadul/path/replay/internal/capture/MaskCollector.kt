@file:Suppress("MagicNumber") // Rectangles are packed as four ints: left, top, right, bottom.

package com.risyadul.path.replay.internal.capture

import android.content.res.Resources
import android.graphics.Matrix
import android.graphics.RectF
import android.text.InputType
import android.text.method.PasswordTransformationMethod
import android.view.SurfaceView
import android.view.TextureView
import android.view.View
import android.view.ViewGroup
import android.webkit.WebView
import android.widget.EditText
import android.widget.ImageView
import android.widget.TextView
import androidx.annotation.MainThread
import com.risyadul.path.replay.internal.config.MaskingRules
import com.risyadul.path.replay.internal.config.RuleSubject

/** Mask rectangles in window pixels, packed as left, top, right, bottom. Reused between captures. */
internal class MaskRects {
    var rects = IntArray(INITIAL * 4)
        private set
    var count = 0
        private set
    var isAborted = false
    var visited = 0

    fun clear() {
        count = 0
        isAborted = false
        visited = 0
    }

    fun add(
        left: Int,
        top: Int,
        right: Int,
        bottom: Int,
    ) {
        if (right <= left || bottom <= top) return
        if ((count + 1) * 4 > rects.size) rects = rects.copyOf(rects.size * 2)
        val i = count * 4
        rects[i] = left
        rects[i + 1] = top
        rects[i + 2] = right
        rects[i + 3] = bottom
        count++
    }

    fun copy(): IntArray = rects.copyOf(count * 4)

    private companion object {
        const val INITIAL = 64
    }
}

/** View tag keys and values that mark a view masked or unmasked. */
internal class MaskTags(
    val maskKey: Int,
    val unmaskKey: Int,
) {
    companion object {
        const val MASK_TAG = "path:mask"
        const val UNMASK_TAG = "path:unmask"
    }
}

/**
 * Walks a root view once (O(n), no allocation per view after warm-up) and collects the window
 * rectangles to paint over: text, inputs, images, WebView/SurfaceView/TextureView/Compose roots,
 * views marked `path:mask` and views matched by mask rules. A view's own decision (tag or rule)
 * beats its parent's; mask beats unmask on the same view; inputs and opaque views (WebView,
 * SurfaceView, TextureView, Compose roots) are unmasked only by a decision on that view itself,
 * never by an inherited one, and password inputs never. Rotated or scaled views mask their whole
 * transformed bounds. Gives up when [collect]'s deadline passes so the capture can be skipped.
 */
@MainThread
@Suppress("TooManyFunctions") // Small helpers keep the per-view walk branch-light.
internal class MaskCollector(
    private val tags: MaskTags,
    private val nanoTime: () -> Long = System::nanoTime,
) {
    private val kinds = HashMap<Class<*>, Int>()
    private val classNamesCache = HashMap<Class<*>, Array<String>>()
    private val entryNames = HashMap<Int, String?>()
    private val subject = Subject()
    private val matrixBounds = RectF()

    private var rules: MaskingRules = MaskingRules.EMPTY
    private var pathIdKey: Int? = null
    private var out = MaskRects()
    private var deadline = 0L
    private var resources: Resources? = null

    private val segmentIndices = IntArray(MAX_DEPTH)
    private val segmentIds = IntArray(MAX_DEPTH)

    /**
     * Fills [into] for [root]; returns false when the walk was aborted at [deadlineNanos] (the
     * result is then incomplete and must not be used). [pathIdTagKey] reads `pathId()` for rules.
     */
    fun collect(
        root: View,
        rules: MaskingRules,
        deadlineNanos: Long,
        into: MaskRects,
        pathIdTagKey: Int? = null,
    ): Boolean {
        into.clear()
        this.rules = rules
        this.out = into
        this.deadline = deadlineNanos
        this.pathIdKey = pathIdTagKey
        this.resources = root.resources
        val width = root.width
        val height = root.height
        visit(root, 0f, 0f, 0, DECISION_INHERIT_NONE, 0, 0, width, height, null, 0)
        this.resources = null
        return !into.isAborted
    }

    @Suppress("LongParameterList", "CyclomaticComplexMethod", "LongMethod", "ReturnCount")
    private fun visit(
        view: View,
        parentX: Float,
        parentY: Float,
        depth: Int,
        inherited: Int,
        clipLeft: Int,
        clipTop: Int,
        clipRight: Int,
        clipBottom: Int,
        transformed: IntArray?,
        indexInParent: Int,
    ) {
        if (out.isAborted) return
        if (view.visibility != View.VISIBLE || view.alpha <= 0f) return
        if (++out.visited and DEADLINE_CHECK_MASK == 0 && nanoTime() - deadline > 0) {
            out.isAborted = true
            return
        }
        val x = parentX + view.left + view.translationX
        val y = parentY + view.top + view.translationY
        var left = x.toInt()
        var top = y.toInt()
        var right = (x + view.width).toInt()
        var bottom = (y + view.height).toInt()
        var ownTransform = transformed
        if (isTransformed(view)) {
            matrixBounds.set(0f, 0f, view.width.toFloat(), view.height.toFloat())
            val matrix: Matrix = view.matrix
            matrix.mapRect(matrixBounds)
            // View.getMatrix() includes translation, rotation and scale around the pivot.
            left = (parentX + view.left + matrixBounds.left).toInt()
            top = (parentY + view.top + matrixBounds.top).toInt()
            right = (parentX + view.left + matrixBounds.right).toInt() + 1
            bottom = (parentY + view.top + matrixBounds.bottom).toInt() + 1
            if (ownTransform == null) ownTransform = intArrayOf(left, top, right, bottom, 0)
        }
        val isOutsideX = right <= clipLeft || left >= clipRight
        val isOutsideY = bottom <= clipTop || top >= clipBottom
        if (isOutsideX || isOutsideY) return

        if (depth > 0 && depth < MAX_DEPTH) {
            segmentIndices[depth] = indexInParent
            segmentIds[depth] = view.id
        }
        val own = ownDecision(view, depth)
        val effective = if (own != DECISION_INHERIT_NONE) own else inherited
        val kind = kindOf(view.javaClass)
        val masked = isMasked(view, kind, own, effective)
        if (masked) {
            if (ownTransform != null) {
                if (ownTransform[4] == 0) {
                    ownTransform[4] = 1
                    out.add(ownTransform[0], ownTransform[1], ownTransform[2], ownTransform[3])
                }
            } else {
                out.add(
                    maxOf(left, clipLeft),
                    maxOf(top, clipTop),
                    minOf(right, clipRight),
                    minOf(bottom, clipBottom),
                )
            }
        }
        if (kind == KIND_OPAQUE || view !is ViewGroup || depth + 1 >= MAX_DEPTH) return
        if (masked && ownTransform != null) return
        val childClipLeft: Int
        val childClipTop: Int
        val childClipRight: Int
        val childClipBottom: Int
        if (view.clipChildren && ownTransform == null) {
            childClipLeft = maxOf(clipLeft, left)
            childClipTop = maxOf(clipTop, top)
            childClipRight = minOf(clipRight, right)
            childClipBottom = minOf(clipBottom, bottom)
        } else {
            childClipLeft = clipLeft
            childClipTop = clipTop
            childClipRight = clipRight
            childClipBottom = clipBottom
        }
        val childX = x - view.scrollX
        val childY = y - view.scrollY
        for (i in 0 until view.childCount) {
            val child = view.getChildAt(i) ?: continue
            visit(
                child,
                childX,
                childY,
                depth + 1,
                effective,
                childClipLeft,
                childClipTop,
                childClipRight,
                childClipBottom,
                ownTransform,
                i,
            )
            if (out.isAborted) return
        }
    }

    private fun isTransformed(view: View): Boolean =
        view.rotation != 0f ||
            view.rotationX != 0f ||
            view.rotationY != 0f ||
            view.scaleX != 1f ||
            view.scaleY != 1f

    private fun isMasked(
        view: View,
        kind: Int,
        own: Int,
        effective: Int,
    ): Boolean {
        if (rules.isMaskAll && kind != KIND_GROUP) return true
        return when (kind) {
            KIND_EDIT -> isPassword(view as TextView) || own != DECISION_UNMASK
            KIND_TEXT -> isTextMasked(view as TextView, effective)
            KIND_IMAGE -> (view as ImageView).drawable != null && effective != DECISION_UNMASK
            // Opaque content (WebView, Compose root, video) is shown only by an unmask on the view itself.
            KIND_OPAQUE -> own != DECISION_UNMASK
            KIND_GROUP -> own == DECISION_MASK && (view as ViewGroup).childCount == 0
            else -> effective == DECISION_MASK
        }
    }

    private fun isTextMasked(
        text: TextView,
        effective: Int,
    ): Boolean =
        when {
            isPassword(text) -> true
            text.text.isNullOrEmpty() && text.hint.isNullOrEmpty() -> effective == DECISION_MASK
            else -> effective != DECISION_UNMASK
        }

    private fun isPassword(view: TextView): Boolean {
        val variation = view.inputType and (InputType.TYPE_MASK_CLASS or InputType.TYPE_MASK_VARIATION)
        return variation == TEXT_PASSWORD ||
            variation == TEXT_VISIBLE_PASSWORD ||
            variation == TEXT_WEB_PASSWORD ||
            variation == NUMBER_PASSWORD ||
            view.transformationMethod is PasswordTransformationMethod
    }

    /** The view's own decision from tags and rules; mask wins over unmask. */
    @Suppress("ReturnCount") // Early exits keep the per-view cost minimal.
    private fun ownDecision(
        view: View,
        depth: Int,
    ): Int {
        val plainTag = view.tag
        if (plainTag == MaskTags.MASK_TAG || view.getTag(tags.maskKey) == true) return DECISION_MASK
        var decision = DECISION_INHERIT_NONE
        if (plainTag == MaskTags.UNMASK_TAG || view.getTag(tags.unmaskKey) == true) decision = DECISION_UNMASK
        if (rules.isEmpty) return decision
        subject.bind(view, depth)
        return when (rules.decide(subject)) {
            MaskingRules.DECISION_MASK -> DECISION_MASK
            MaskingRules.DECISION_UNMASK -> DECISION_UNMASK
            else -> decision
        }
    }

    private fun kindOf(type: Class<*>): Int =
        kinds.getOrPut(type) {
            when {
                EditText::class.java.isAssignableFrom(type) -> KIND_EDIT
                TextView::class.java.isAssignableFrom(type) -> KIND_TEXT
                ImageView::class.java.isAssignableFrom(type) -> KIND_IMAGE
                WebView::class.java.isAssignableFrom(type) ||
                    SurfaceView::class.java.isAssignableFrom(type) ||
                    TextureView::class.java.isAssignableFrom(type) ||
                    type.name == COMPOSE_VIEW -> KIND_OPAQUE
                ViewGroup::class.java.isAssignableFrom(type) -> KIND_GROUP
                else -> KIND_OTHER
            }
        }

    private fun classNamesOf(type: Class<*>): Array<String> =
        classNamesCache.getOrPut(type) {
            val names = ArrayList<String>()
            var current: Class<*>? = type
            while (current != null && current != Any::class.java) {
                names.add(simpleNameOf(current))
                names.add(current.name)
                if (current == View::class.java) break
                current = current.superclass
            }
            names.toTypedArray()
        }

    private fun simpleNameOf(type: Class<*>): String = type.simpleName.ifEmpty { type.name.substringAfterLast('.') }

    @Suppress("ReturnCount") // Guard clauses around a cached resource lookup.
    private fun entryName(id: Int): String? {
        val res = resources
        if (res == null || id == View.NO_ID || id ushr PACKAGE_SHIFT == 0) return null
        if (entryNames.containsKey(id)) return entryNames[id]
        val name =
            try {
                res.getResourceEntryName(id)
            } catch (_: Resources.NotFoundException) {
                null
            }
        if (entryNames.size >= MAX_CACHED_IDS) entryNames.clear()
        entryNames[id] = name
        return name
    }

    /** Mutable [RuleSubject] reused for every view; the selector matches autocapture's format. */
    private inner class Subject : RuleSubject {
        private var view: View? = null
        private var depth = 0
        private var cachedSelector: String? = null

        fun bind(
            view: View,
            depth: Int,
        ) {
            this.view = view
            this.depth = depth
            cachedSelector = null
        }

        override val pathId: String?
            get() {
                val key = pathIdKey ?: return null
                if (!rules.usesPathId) return null
                return view?.getTag(key) as? String
            }

        override val classNames: Array<String> get() = classNamesOf(checkNotNull(view).javaClass)

        override val simpleName: String get() = classNamesOf(checkNotNull(view).javaClass)[0]

        override fun selector(): String = cachedSelector ?: buildSelector().also { cachedSelector = it }

        private fun buildSelector(): String {
            val builder = StringBuilder(ROOT)
            var ancestor: View? = view
            val chain = arrayOfNulls<View>(depth + 1)
            for (d in depth downTo 0) {
                chain[d] = ancestor
                ancestor = ancestor?.parent as? View
            }
            for (d in 1..depth) {
                val node = chain[d] ?: break
                val name = classNamesOf(node.javaClass)[0]
                builder
                    .append('>')
                    .append(name)
                    .append(":eq(")
                    .append(segmentIndices[d])
                    .append(')')
                entryName(segmentIds[d])?.let { builder.append('#').append(it) }
            }
            return builder.toString()
        }
    }

    companion object {
        private const val DECISION_INHERIT_NONE = 0
        private const val DECISION_MASK = 1
        private const val DECISION_UNMASK = 2
        private const val KIND_OTHER = 0
        private const val KIND_GROUP = 1
        private const val KIND_TEXT = 2
        private const val KIND_EDIT = 3
        private const val KIND_IMAGE = 4
        private const val KIND_OPAQUE = 5
        private const val MAX_DEPTH = 128
        private const val DEADLINE_CHECK_MASK = 31
        private const val PACKAGE_SHIFT = 24
        private const val MAX_CACHED_IDS = 4_096
        private const val ROOT = "[root]"
        private const val COMPOSE_VIEW = "androidx.compose.ui.platform.AndroidComposeView"
        private const val TEXT_PASSWORD = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
        private const val TEXT_VISIBLE_PASSWORD =
            InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD
        private const val TEXT_WEB_PASSWORD = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_WEB_PASSWORD
        private const val NUMBER_PASSWORD = InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_VARIATION_PASSWORD
    }
}
