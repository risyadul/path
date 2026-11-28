package com.risyadul.path.sample

import android.app.Application
import com.risyadul.path.Path
import com.risyadul.path.PathConfig

class SampleApplication : Application() {
    override fun onCreate() {
        super.onCreate()
        Path.init(
            this,
            PathConfig(
                writeKey = BuildConfig.PATH_WRITE_KEY,
                endpoint = BuildConfig.PATH_ENDPOINT,
                debugLogging = BuildConfig.DEBUG,
            ),
        )
    }
}
