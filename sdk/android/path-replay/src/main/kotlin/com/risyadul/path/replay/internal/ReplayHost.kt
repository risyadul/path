package com.risyadul.path.replay.internal

import android.os.Build
import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.capture.PathCapture
import com.risyadul.path.internal.capture.ReplayBridge
import com.risyadul.path.replay.internal.net.ReplayTarget
import com.risyadul.path.replay.internal.wire.ReplayContextInfo

/** What replay reads from path-core; faked in tests. Every member is a volatile read. */
internal interface ReplayHost {
    /** Analytics consent given and not disabled by remote config or blocked app version. */
    val isRecording: Boolean
    val isKilled: Boolean
    val networkType: String
    val target: ReplayTarget?
    val context: ReplayContextInfo
}

internal object CoreReplayHost : ReplayHost {
    override val isRecording: Boolean get() = PathCapture.isRecording
    override val isKilled: Boolean get() = KillSwitch.isTripped
    override val networkType: String get() = ReplayBridge.networkType

    override val target: ReplayTarget?
        get() = ReplayBridge.target?.let { ReplayTarget(it.endpoint.trimEnd('/'), it.writeKey, it.userAgent) }

    override val context: ReplayContextInfo
        get() {
            val device = ReplayBridge.device
            return ReplayContextInfo(
                appVersion = device?.appVersion.orEmpty(),
                appBuild = device?.appBuild.orEmpty(),
                osName = OS_NAME,
                osVersion = device?.osVersion ?: Build.VERSION.RELEASE.orEmpty(),
                deviceModel = device?.model ?: Build.MODEL.orEmpty(),
                sdkName = device?.sdkName ?: SDK_NAME,
                sdkVersion = device?.sdkVersion.orEmpty(),
            )
        }

    private const val OS_NAME = "Android"
    private const val SDK_NAME = "path-android"
}
