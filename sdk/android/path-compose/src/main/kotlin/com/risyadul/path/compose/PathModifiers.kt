@file:JvmName("PathModifiers")

package com.risyadul.path.compose

import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.semantics

/**
 * Sets a stable id that autocaptured taps on this element report as `path_id`, so heatmaps and
 * defined events survive layout changes. Without it Path falls back to `Modifier.testTag`.
 */
public fun Modifier.pathId(id: String): Modifier = semantics { this[PathSemantics.PathId] = id }

/**
 * Marks this element and everything inside it as sensitive: autocaptured taps never read their
 * text or content descriptions. Text fields and password fields are always treated as masked.
 */
public fun Modifier.pathMask(): Modifier = semantics { this[PathSemantics.PathMask] = true }
