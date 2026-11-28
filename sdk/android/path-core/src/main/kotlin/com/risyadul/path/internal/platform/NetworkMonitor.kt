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
 * Callbacks run on the platform's connectivity thread and only update volatile fields.
 */
internal class NetworkMonitor(
    private val context: Context,
    private val onAvailable: () -> Unit,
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

    private val callback =
        object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                KillSwitch.guard {
                    refresh()
                    onAvailable()
                }
            }

            override fun onLost(network: Network) {
                KillSwitch.guard { refresh() }
            }

            override fun onCapabilitiesChanged(
                network: Network,
                capabilities: NetworkCapabilities,
            ) {
                KillSwitch.guard { refresh() }
            }
        }

    /** Registers the callback; a device that refuses registration keeps the last known state. */
    fun start() {
        val manager = connectivity() ?: return
        refresh()
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
                manager.registerDefaultNetworkCallback(callback)
            } else {
                val request =
                    NetworkRequest
                        .Builder()
                        .addCapability(
                            NetworkCapabilities.NET_CAPABILITY_INTERNET,
                        ).build()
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

    private fun refresh() {
        val manager = connectivity() ?: return
        val network = manager.activeNetwork
        val capabilities = network?.let(manager::getNetworkCapabilities)
        isConnected = network != null
        type =
            when {
                network == null -> TYPE_NONE
                capabilities == null -> TYPE_UNKNOWN
                capabilities.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
                capabilities.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
                capabilities.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "ethernet"
                capabilities.hasTransport(NetworkCapabilities.TRANSPORT_VPN) -> "vpn"
                else -> TYPE_UNKNOWN
            }
        val telephony = context.getSystemService(Context.TELEPHONY_SERVICE) as? TelephonyManager
        carrier = telephony?.networkOperatorName.orEmpty()
    }

    private fun connectivity(): ConnectivityManager? =
        context.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager

    private companion object {
        const val TYPE_UNKNOWN = "unknown"
        const val TYPE_NONE = "none"
    }
}
