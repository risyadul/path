@file:JvmName("PathReplayConsent")

package com.risyadul.path.replay

import com.risyadul.path.Path

/** Gives session replay consent (separate from [Path.optIn]); same as [PathReplay.optIn]. */
public fun Path.optInReplay() {
    PathReplay.optIn()
}

/** Withdraws session replay consent and deletes pending replay data; same as [PathReplay.optOut]. */
public fun Path.optOutReplay() {
    PathReplay.optOut()
}
