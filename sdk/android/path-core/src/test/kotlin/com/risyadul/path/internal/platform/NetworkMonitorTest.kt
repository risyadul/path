package com.risyadul.path.internal.platform

import android.net.NetworkCapabilities
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.shadows.ShadowNetwork
import org.robolectric.shadows.ShadowNetworkCapabilities

@RunWith(RobolectricTestRunner::class)
class NetworkMonitorTest {
    private var carrierReads = 0
    private var availableCalls = 0
    private val monitor =
        NetworkMonitor(RuntimeEnvironment.getApplication(), onAvailable = { availableCalls++ }) {
            carrierReads++
            "Carrier"
        }
    private val network = ShadowNetwork.newInstance(1)

    @Test
    fun typesComeFromTheCallbackCapabilities() {
        monitor.callback.onAvailable(network)
        monitor.callback.onCapabilitiesChanged(network, capabilities(NetworkCapabilities.TRANSPORT_WIFI))
        assertEquals("wifi", monitor.type)
        monitor.callback.onCapabilitiesChanged(network, capabilities(NetworkCapabilities.TRANSPORT_VPN))
        assertEquals("other", monitor.type)
        monitor.callback.onCapabilitiesChanged(network, capabilities(NetworkCapabilities.TRANSPORT_CELLULAR))
        assertEquals("cellular", monitor.type)

        assertTrue(monitor.isConnected)
        assertEquals("Carrier", monitor.carrier)
        assertEquals(1, carrierReads)
        assertEquals(1, availableCalls)
    }

    @Test
    fun losingAnotherNetworkKeepsTheCurrentOne() {
        monitor.callback.onAvailable(network)
        monitor.callback.onCapabilitiesChanged(network, capabilities(NetworkCapabilities.TRANSPORT_ETHERNET))
        monitor.callback.onLost(ShadowNetwork.newInstance(2))
        assertTrue(monitor.isConnected)
        assertEquals("ethernet", monitor.type)

        monitor.callback.onLost(network)
        assertFalse(monitor.isConnected)
        assertEquals("none", monitor.type)
    }

    @Test
    fun mapsEveryTransportToTheSchemaValues() {
        assertEquals("unknown", NetworkMonitor.typeOf(null))
        assertEquals("other", NetworkMonitor.typeOf(capabilities(NetworkCapabilities.TRANSPORT_BLUETOOTH)))
        assertEquals(
            "wifi",
            NetworkMonitor.typeOf(capabilities(NetworkCapabilities.TRANSPORT_VPN, NetworkCapabilities.TRANSPORT_WIFI)),
        )
    }

    private fun capabilities(vararg transports: Int): NetworkCapabilities {
        val capabilities = ShadowNetworkCapabilities.newInstance()
        transports.forEach { shadowOf(capabilities).addTransportType(it) }
        return capabilities
    }
}
