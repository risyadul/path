package com.risyadul.path.sample

import android.app.Application

class SampleApplication : Application() {
    override fun onCreate() {
        super.onCreate()
        SampleAnalytics.init(this)
    }
}
