package com.risyadul.path.sample

import android.app.Application
import android.view.View
import com.risyadul.path.Path
import com.risyadul.path.PathConfig
import com.risyadul.path.autocapture.PathAutocapture
import com.risyadul.path.autocapture.pathId

/** The `withPath` flavor: every sample action goes to the Path SDK, and taps and screens are autocaptured. */
object SampleAnalytics {
    fun init(application: Application) {
        Path.init(
            application,
            PathConfig(
                writeKey = BuildConfig.PATH_WRITE_KEY,
                endpoint = BuildConfig.PATH_ENDPOINT,
                debugLogging = BuildConfig.DEBUG,
            ),
        )
        PathAutocapture.install(application)
    }

    /** Gives a view a stable element id for autocapture and heatmaps. */
    fun tag(
        view: View,
        elementId: String,
    ) {
        view.pathId(elementId)
    }

    fun optIn() = Path.optIn()

    fun optOut() = Path.optOut()

    fun flush() = Path.flush()

    fun track(
        event: String,
        properties: Map<String, Any?>,
    ) = Path.track(event, properties)

    fun screen(
        name: String,
        properties: Map<String, Any?>? = null,
    ) = Path.screen(name, properties)
}
