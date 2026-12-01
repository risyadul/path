@file:Suppress("MagicNumber") // Rectangles are packed as four ints: left, top, right, bottom.

package com.risyadul.path.replay.internal.capture

import android.content.res.Resources
import android.graphics.Matrix
import android.graphics.RectF
import android.graphics.drawable.BitmapDrawable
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

    /** Drops every rectangle added after the first [newCount]. */
    fun truncate(newCount: Int) {
        if (newCount in 0 until count) count = newCount
    }

    fun copy(): IntArray = rects.copyOf(count * 4)

    /** True when these are exactly [other]'s rectangles, in the same order. */
    fun matches(other: IntArray): Boolean {
        if (other.size != count * 4) return false
        for (i in other.indices) if (rects[i] != other[i]) return false
        return true
    }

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
 * never by an inherited one, and password inputs never. App and third-party classes that override
 * `onDraw` or `dispatchDraw` (checked once per class) and views with bitmap backgrounds are masked
 * unless unmasked. A group masked on itself paints its whole bounds unless a descendant is
 * unmasked. Rotated or scaled views mask their whole transformed bounds, and their descendants are
 * never skipped by an untransformed clip test. Gives up when [collect]'s deadline passes so the
 * capture can be skipped.
 */
@MainThread
@Suppress("TooManyFunctions") // Small helpers keep the per-view walk branch-light.
internal class MaskCollector(
    private val tags: MaskTags,
    private val customDrawn: CustomDrawnClasses = CustomDrawnClasses(),
    private val nanoTime: () -> Long = System::nanoTime,
) {
    private val traits = HashMap<Class<*>, Int>()
    private val classNamesCache = HashMap<Class<*>, Array<String>>()

    /** Rule decisions per class while [MaskingRules.isClassOnly]; cleared when the rules change. */
    private val classDecisions = HashMap<Class<*>, Int>()
    private val entryNames = HashMap<Int, String?>()
    private val subject = Subject()
    private val matrixBounds = RectF()

    private var rules: MaskingRules = MaskingRules.EMPTY
    private var pathIdKey: Int? = null
    private var out = MaskRects()
    private var deadline = 0L
    private var resources: Resources? = null
    private var revealed = 0
    private var coldLookups = 0

    /**
     * True when the last walk filled per-class or per-id caches (reflection, class names, resource
     * entry names). That one-time cost does not recur for those classes, so an overrun it caused
     * is not held against replay.
     */
    val wasWarmingUp: Boolean get() = coldLookups > 0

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
        if (rules !== this.rules) classDecisions.clear()
        this.rules = rules
        this.out = into
        this.deadline = deadlineNanos
        this.pathIdKey = pathIdTagKey
        this.resources = root.resources
        this.revealed = 0
        this.coldLookups = 0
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
        // Under a transformed ancestor these bounds are untransformed, so they cannot be clipped.
        if (transformed == null) {
            val isOutsideX = right <= clipLeft || left >= clipRight
            val isOutsideY = bottom <= clipTop || top >= clipBottom
            if (isOutsideX || isOutsideY) return
        }

        if (depth > 0 && depth < MAX_DEPTH) {
            segmentIndices[depth] = indexInParent
            segmentIds[depth] = view.id
        }
        val own = ownDecision(view, depth)
        val effective = if (own != DECISION_INHERIT_NONE) own else inherited
        val traits = traitsOf(view.javaClass)
        val kind = traits and KIND_MASK
        val masked = isMasked(view, traits, own, effective)
        if (!masked && own == DECISION_UNMASK) revealed++
        val isWalked = kind != KIND_OPAQUE && view is ViewGroup && view.childCount > 0 && depth + 1 < MAX_DEPTH
        // A masked group is painted after its children, as a whole, unless one of them is unmasked.
        if (masked && (!isWalked || ownTransform != null)) {
            addMask(ownTransform, left, top, right, bottom, clipLeft, clipTop, clipRight, clipBottom)
        }
        if (!isWalked || (masked && ownTransform != null)) return
        view as ViewGroup
        val firstChildRect = out.count
        val revealedBefore = revealed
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
                if (masked) DECISION_MASK else effective,
                childClipLeft,
                childClipTop,
                childClipRight,
                childClipBottom,
                ownTransform,
                i,
            )
            if (out.isAborted) return
        }
        if (masked && revealed == revealedBefore) {
            // With clipChildren off, children may draw outside the group: keep their rectangles.
            if (view.clipChildren) out.truncate(firstChildRect)
            addMask(null, left, top, right, bottom, clipLeft, clipTop, clipRight, clipBottom)
        }
    }

    @Suppress("LongParameterList")
    private fun addMask(
        transform: IntArray?,
        left: Int,
        top: Int,
        right: Int,
        bottom: Int,
        clipLeft: Int,
        clipTop: Int,
        clipRight: Int,
        clipBottom: Int,
    ) {
        if (transform == null) {
            out.add(maxOf(left, clipLeft), maxOf(top, clipTop), minOf(right, clipRight), minOf(bottom, clipBottom))
        } else if (transform[4] == 0) {
            transform[4] = 1
            out.add(transform[0], transform[1], transform[2], transform[3])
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
        traits: Int,
        own: Int,
        effective: Int,
    ): Boolean {
        val kind = traits and KIND_MASK
        return when {
            rules.isMaskAll && kind != KIND_GROUP -> true
            kind == KIND_EDIT -> isPassword(view as TextView) || own != DECISION_UNMASK
            // Opaque content (WebView, Compose root, video) is shown only by an unmask on the view itself.
            kind == KIND_OPAQUE -> own != DECISION_UNMASK
            isMaskedByKind(view, kind, own, effective) -> true
            effective == DECISION_UNMASK -> false
            else -> traits and TRAIT_CUSTOM_DRAWN != 0 || view.background is BitmapDrawable
        }
    }

    private fun isMaskedByKind(
        view: View,
        kind: Int,
        own: Int,
        effective: Int,
    ): Boolean =
        when (kind) {
            KIND_TEXT -> isTextMasked(view as TextView, effective)
            KIND_IMAGE -> (view as ImageView).drawable != null && effective != DECISION_UNMASK
            KIND_GROUP -> own == DECISION_MASK
            else -> effective == DECISION_MASK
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
        val ruled =
            if (rules.isClassOnly) {
                classDecisions.getOrPut(view.javaClass) { decideByRules(view, depth) }
            } else {
                decideByRules(view, depth)
            }
        return when (ruled) {
            MaskingRules.DECISION_MASK -> DECISION_MASK
            MaskingRules.DECISION_UNMASK -> DECISION_UNMASK
            else -> decision
        }
    }

    private fun decideByRules(
        view: View,
        depth: Int,
    ): Int {
        subject.bind(view, depth)
        return rules.decide(subject)
    }

    /**
     * The view kind plus [TRAIT_CUSTOM_DRAWN], computed once per class. Until [customDrawn] knows
     * the class, it counts as custom-drawn: masked unless unmasked.
     */
    private fun traitsOf(type: Class<*>): Int = traits[type] ?: resolveTraits(type)

    private fun resolveTraits(type: Class<*>): Int {
        coldLookups++
        val kind = kindOf(type)
        val isDrawn = customDrawn.lookup(type) ?: return kind or TRAIT_CUSTOM_DRAWN
        val value = if (isDrawn) kind or TRAIT_CUSTOM_DRAWN else kind
        traits[type] = value
        return value
    }

    private fun kindOf(type: Class<*>): Int =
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

    private fun classNamesOf(type: Class<*>): Array<String> =
        classNamesCache.getOrPut(type) {
            coldLookups++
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
        coldLookups++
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
        private const val KIND_MASK = 0xFF
        private const val TRAIT_CUSTOM_DRAWN = 0x100
        private const val MAX_DEPTH = 128
        private const val DEADLINE_CHECK_MASK = 7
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
