package com.risyadul.path.internal.platform

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.os.Build
import android.telephony.TelephonyManager
import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.PathLog

/**
 * Tracks connectivity for event context and calls [onAvailable] when a network becomes usable.
 * Callbacks run on the platform's connectivity thread and only update volatile fields from the
 * values they are handed: the network type comes from the callback's [NetworkCapabilities] and
 * the carrier name (a binder call) is read only when a network becomes available.
 */
internal class NetworkMonitor(
    private val context: Context,
    private val onAvailable: () -> Unit,
    private val readCarrier: () -> String = { carrierOf(context) },
) {
    @Volatile
    var type: String = TYPE_UNKNOWN
        private set

    @Volatile
    var carrier: String = ""
        private set

    @Volatile
    var isConnected: Boolean = true
        private set

    @Volatile
    private var current: Network? = null

    val callback =
        object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                KillSwitch.guard {
                    current = network
                    isConnected = true
                    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) {
                        // Before API 26 onCapabilitiesChanged is not guaranteed to follow.
                        type = typeOf(connectivity()?.getNetworkCapabilities(network))
                    }
                    carrier = readCarrier()
                    onAvailable()
                }
            }

            override fun onLost(network: Network) {
                KillSwitch.guard {
                    if (network != current) return@guard
                    current = null
                    isConnected = false
                    type = TYPE_NONE
                }
            }

            override fun onCapabilitiesChanged(
                network: Network,
                capabilities: NetworkCapabilities,
            ) {
                KillSwitch.guard {
                    if (current == null || network == current) type = typeOf(capabilities)
                }
            }
        }

    /** Reads the current state once, then registers the callback. Worker thread only. */
    fun start() {
        val manager = connectivity() ?: return
        val network = manager.activeNetwork
        current = network
        isConnected = network != null
        type = if (network == null) TYPE_NONE else typeOf(manager.getNetworkCapabilities(network))
        carrier = readCarrier()
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
                manager.registerDefaultNetworkCallback(callback)
            } else {
                val request =
                    NetworkRequest
                        .Builder()
                        .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
                        .build()
                manager.registerNetworkCallback(request, callback)
            }
        } catch (failure: SecurityException) {
            PathLog.debug("Network callback unavailable: ${failure.javaClass.simpleName}")
        } catch (
            // ConnectivityManager.TooManyRequestsException (not public before API 30)
            // when the app already holds too many callbacks.
            @Suppress("TooGenericExceptionCaught") failure: RuntimeException,
        ) {
            PathLog.debug("Network callback unavailable: ${failure.javaClass.simpleName}")
        }
    }

    /** Unregisters the callback; harmless when it was never registered. */
    fun stop() {
        try {
            connectivity()?.unregisterNetworkCallback(callback)
        } catch (_: IllegalArgumentException) {
            // Not registered.
        }
    }

    private fun connectivity(): ConnectivityManager? =
        context.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager

    companion object {
        private const val TYPE_UNKNOWN = "unknown"
        private const val TYPE_NONE = "none"

        /** `context.network.type`: wifi, cellular, ethernet, other (VPN, Bluetooth…) or unknown. */
        fun typeOf(capabilities: NetworkCapabilities?): String =
            when {
                capabilities == null -> TYPE_UNKNOWN
                capabilities.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
                capabilities.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
                capabilities.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "ethernet"
                else -> "other"
            }

        private fun carrierOf(context: Context): String =
            (context.getSystemService(Context.TELEPHONY_SERVICE) as? TelephonyManager)?.networkOperatorName.orEmpty()
    }
}
