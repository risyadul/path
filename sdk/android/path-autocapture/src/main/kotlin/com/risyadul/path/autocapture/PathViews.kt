@file:JvmName("PathViews")

package com.risyadul.path.autocapture

import android.view.View

/**
 * Sets a stable id that autocaptured taps on this view, or on views inside it, report as
 * `path_id`. Heatmaps and defined events can then match the element even when the layout changes.
 * Pass null to clear it.
 */
public fun View.pathId(id: String?) {
    setTag(R.id.path_element_id, id)
}

/** The id set by [pathId], or null. */
public val View.pathId: String?
    get() = getTag(R.id.path_element_id) as? String

/**
 * Marks this view and everything inside it as sensitive: autocaptured taps never read their text
 * or accessibility labels. Text inputs and password fields are always treated as masked.
 */
@JvmOverloads
public fun View.pathMask(masked: Boolean = true) {
    setTag(R.id.path_mask, if (masked) true else null)
}
