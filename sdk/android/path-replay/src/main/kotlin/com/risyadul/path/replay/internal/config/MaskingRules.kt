package com.risyadul.path.replay.internal.config

import org.json.JSONArray
import org.json.JSONObject

/** The view a rule is matched against; [selector] is computed only when a selector rule needs it. */
internal interface RuleSubject {
    val pathId: String?

    /** Simple and fully qualified names of the view's class and its superclasses up to `View`. */
    val classNames: Array<String>

    val simpleName: String

    fun selector(): String
}

internal class MaskingRule(
    val isUnmask: Boolean,
    val className: String?,
    val pathId: String?,
    val selector: String?,
) {
    fun matches(subject: RuleSubject): Boolean =
        (pathId == null || pathId == subject.pathId) &&
            (className == null || subject.classNames.contains(className)) &&
            (selector == null || selector == subject.selector())
}

/**
 * Compiled `masking_rules` (spec/schema/v1/config-response.json, fail-closed reader in
 * spec/README.md). Rules are indexed by path id, class name and the last selector segment's class,
 * so a view costs a few hash lookups however many rules there are. A mask rule beats an unmask
 * rule on the same view.
 */
@Suppress("LongParameterList") // Private: built only by parse() and of().
internal class MaskingRules private constructor(
    private val byPathId: Map<String, List<MaskingRule>>,
    private val byClass: Map<String, List<MaskingRule>>,
    private val bySelectorClass: Map<String, List<MaskingRule>>,
    /** Rules that cannot be indexed (a selector without a class segment); checked on every view. */
    private val unindexed: List<MaskingRule>,
    /** A mask rule whose criteria were all unknown: every element is masked. */
    val isMaskAll: Boolean,
    /** Number of mask-all fallbacks applied (`path.config.masking_rule_fallback`). */
    val fallbackCount: Int,
    val size: Int,
    /** Every rule matches on class names alone, so a view's decision depends only on its class. */
    val isClassOnly: Boolean,
) {
    val isEmpty: Boolean get() = size == 0
    val usesPathId: Boolean get() = byPathId.isNotEmpty()

    /** [DECISION_MASK], [DECISION_UNMASK] or [DECISION_NONE] for [subject]. */
    @Suppress("ReturnCount") // Stops at the first mask: nothing can override it.
    fun decide(subject: RuleSubject): Int {
        if (isEmpty) return DECISION_NONE
        var decision = DECISION_NONE
        subject.pathId?.let { id -> decision = merge(decision, byPathId[id], subject) }
        if (decision == DECISION_MASK) return decision
        if (byClass.isNotEmpty()) {
            for (name in subject.classNames) {
                decision = merge(decision, byClass[name], subject)
                if (decision == DECISION_MASK) return decision
            }
        }
        if (bySelectorClass.isNotEmpty()) decision = merge(decision, bySelectorClass[subject.simpleName], subject)
        if (decision == DECISION_MASK || unindexed.isEmpty()) return decision
        return merge(decision, unindexed, subject)
    }

    private fun merge(
        current: Int,
        candidates: List<MaskingRule>?,
        subject: RuleSubject,
    ): Int {
        if (candidates == null) return current
        var decision = current
        for (rule in candidates) {
            if (!rule.matches(subject)) continue
            if (!rule.isUnmask) return DECISION_MASK
            decision = DECISION_UNMASK
        }
        return decision
    }

    companion object {
        const val DECISION_NONE = 0
        const val DECISION_MASK = 1
        const val DECISION_UNMASK = 2
        private const val MAX_RULES = 200
        private val KNOWN_RULE_FIELDS = setOf("match", "action")

        val EMPTY = MaskingRules(emptyMap(), emptyMap(), emptyMap(), emptyList(), false, 0, 0, isClassOnly = true)

        fun of(rules: List<MaskingRule>): MaskingRules = build(rules, isMaskAll = false, fallbacks = 0)

        fun parse(array: JSONArray?): MaskingRules {
            if (array == null) return EMPTY
            val rules = ArrayList<MaskingRule>()
            var fallbacks = 0
            for (i in 0 until minOf(array.length(), MAX_RULES)) {
                when (val parsed = parseRule(array.opt(i))) {
                    null -> Unit
                    MASK_ALL -> fallbacks++
                    else -> rules.add(parsed)
                }
            }
            return build(rules, isMaskAll = fallbacks > 0, fallbacks = fallbacks)
        }

        private val MASK_ALL = MaskingRule(isUnmask = false, className = null, pathId = null, selector = null)

        /** Returns null for a discarded rule and [MASK_ALL] for a mask rule without known criteria. */
        @Suppress("ReturnCount", "CyclomaticComplexMethod") // One branch per reader rule in spec/README.md.
        private fun parseRule(item: Any?): MaskingRule? {
            val rule = item as? JSONObject ?: return MASK_ALL
            val isUnmask = rule.opt("action") == "unmask"
            val hasUnknownField = rule.keys().asSequence().any { it !in KNOWN_RULE_FIELDS }
            val match = rule.opt("match") as? JSONObject
            var hasUnknownKey = match == null
            var className: String? = null
            var pathId: String? = null
            var selector: String? = null
            match?.keys()?.forEach { key ->
                val value = (match.opt(key) as? String)?.takeIf { it.isNotEmpty() }
                when {
                    value == null -> hasUnknownKey = true
                    key == "class" -> className = value
                    key == "path_id" -> pathId = value
                    key == "selector" -> selector = value
                    else -> hasUnknownKey = true
                }
            }
            if (isUnmask && (hasUnknownField || hasUnknownKey)) return null
            if (className == null && pathId == null && selector == null) return if (isUnmask) null else MASK_ALL
            return MaskingRule(isUnmask, className, pathId, selector)
        }

        private fun build(
            rules: List<MaskingRule>,
            isMaskAll: Boolean,
            fallbacks: Int,
        ): MaskingRules {
            val byPathId = HashMap<String, MutableList<MaskingRule>>()
            val byClass = HashMap<String, MutableList<MaskingRule>>()
            val bySelector = HashMap<String, MutableList<MaskingRule>>()
            val unindexed = ArrayList<MaskingRule>()
            for (rule in rules) {
                val pathId = rule.pathId
                val className = rule.className
                val selectorClass = rule.selector?.let(::lastSegmentClass)
                when {
                    pathId != null -> byPathId.getOrPut(pathId, ::ArrayList).add(rule)
                    className != null -> byClass.getOrPut(className, ::ArrayList).add(rule)
                    selectorClass != null -> bySelector.getOrPut(selectorClass, ::ArrayList).add(rule)
                    else -> unindexed.add(rule)
                }
            }
            val isClassOnly = rules.all { it.className != null && it.pathId == null && it.selector == null }
            return MaskingRules(
                byPathId,
                byClass,
                bySelector,
                unindexed,
                isMaskAll,
                fallbacks,
                rules.size + fallbacks,
                isClassOnly,
            )
        }

        /** `…>CardView:eq(0)#pickup` → `CardView`; null for `[root]` or an unparsable selector. */
        internal fun lastSegmentClass(selector: String): String? {
            val segment = selector.substringAfterLast('>')
            val name = segment.substringBefore(':').substringBefore('#')
            return name.takeIf { it.isNotEmpty() && it != "[root]" }
        }
    }
}
