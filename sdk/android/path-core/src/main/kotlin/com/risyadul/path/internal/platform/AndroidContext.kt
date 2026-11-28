package com.risyadul.path.internal.platform

import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import com.risyadul.path.internal.event.DeviceInfo
import com.risyadul.path.internal.event.DynamicContext
import java.util.Locale

/** Reads app, device and display facts. Call only from the SDK worker thread. */
internal class AndroidContext(
    private val context: Context,
    private val network: NetworkMonitor,
) {
    fun deviceInfo(): DeviceInfo {
        val packageName = context.packageName
        var versionName = UNKNOWN_VERSION
        var build = ""
        try {
            val info = context.packageManager.getPackageInfo(packageName, 0)
            versionName = info.versionName?.takeIf { it.isNotEmpty() } ?: UNKNOWN_VERSION
            build =
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                    info.longVersionCode.toString()
                } else {
                    @Suppress("DEPRECATION")
                    info.versionCode.toString()
                }
        } catch (_: PackageManager.NameNotFoundException) {
            // Keep the defaults; the package always exists for the running app.
        }
        return DeviceInfo(
            appId = packageName,
            appVersion = versionName,
            appBuild = build,
            model = Build.MODEL.orEmpty(),
            manufacturer = Build.MANUFACTURER.orEmpty(),
            osVersion = Build.VERSION.RELEASE.orEmpty(),
        )
    }

    fun dynamic(): DynamicContext {
        val metrics = context.resources.displayMetrics
        val density = metrics.density.toDouble().takeIf { it > 0.0 } ?: 1.0
        return DynamicContext(
            widthDp = metrics.widthPixels / density,
            heightDp = metrics.heightPixels / density,
            density = density,
            networkType = network.type,
            carrier = network.carrier,
            locale = Locale.getDefault().toLanguageTag(),
        )
    }

    companion object {
        const val UNKNOWN_VERSION = "unknown"
    }
}
