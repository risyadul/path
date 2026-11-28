package com.risyadul.path.compose

import androidx.compose.ui.semantics.SemanticsPropertyKey

/** Semantics keys read by Path's Compose tap capture. */
internal object PathSemantics {
    val PathId = SemanticsPropertyKey<String>("PathId")
    val PathMask = SemanticsPropertyKey<Boolean>("PathMask")
}
