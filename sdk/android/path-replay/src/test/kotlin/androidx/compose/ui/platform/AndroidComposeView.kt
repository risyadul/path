package androidx.compose.ui.platform

import android.content.Context
import android.widget.FrameLayout

/**
 * Test stand-in with the class name of Compose's root view: path-replay has no Compose
 * dependency and recognises Compose roots by this name.
 */
class AndroidComposeView(
    context: Context,
) : FrameLayout(context)
