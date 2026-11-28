@file:JvmName("PathReplayViews")

package com.risyadul.path.replay

import android.view.View

/**
 * Shows this view and everything inside it in session replay, overriding masks inherited from
 * parents (a view's own setting beats its parent's). Text inputs stay masked unless unmasked
 * themselves; password and other secure inputs are always masked. Mask a view with
 * `View.pathMask()` from path-autocapture (or the tag `"path:mask"`); a mask on the same view wins.
 */
@JvmOverloads
public fun View.pathUnmask(unmasked: Boolean = true) {
    setTag(R.id.path_unmask, if (unmasked) true else null)
}
