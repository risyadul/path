package com.risyadul.path.sample

import android.app.Application
import android.view.View

/**
 * The `withoutPath` flavor: the same app with no analytics SDK on the classpath. Macrobenchmarks
 * compare its start-up and frame timing with the `withPath` flavor.
 */
@Suppress("UNUSED_PARAMETER")
object SampleAnalytics {
    fun init(application: Application) = Unit

    fun tag(
        view: View,
        elementId: String,
    ) = Unit

    fun optIn() = Unit

    fun optOut() = Unit

    fun flush() = Unit

    fun track(
        event: String,
        properties: Map<String, Any?>,
    ) = Unit

    fun screen(
        name: String,
        properties: Map<String, Any?>? = null,
    ) = Unit
}
