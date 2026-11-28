package com.risyadul.path.internal.capture

import com.risyadul.path.internal.Command
import com.risyadul.path.internal.CoreHarness
import com.risyadul.path.internal.SpecFiles
import com.risyadul.path.internal.net.FakeTransport
import com.risyadul.path.internal.store.PathDatabase
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment

@RunWith(RobolectricTestRunner::class)
class CaptureCommandTest {
    private val database = PathDatabase(RuntimeEnvironment.getApplication())
    private val transport = FakeTransport()

    @After
    fun close() {
        database.close()
    }

    @Test
    fun autocaptureAndNetworkErrorEventsConform() {
        val harness = optedIn()
        harness.send(Command.Register(mapOf("build" to "test")))
        harness.screen("Home")
        harness.send(
            Command.Capture(harness.now) { AutocaptureEvent("\$tap", mapOf("\$rage_tap" to "true"), element()) },
        )
        harness.send(Command.Capture(harness.now) { NetworkErrorEvent("\$network_error", emptyMap(), network()) })

        val events = harness.storedJson()
        assertEquals(3, events.size)
        events.forEach { assertConforms(it) }
        val tap = harness.stored()[1]
        assertEquals("autocapture", tap["type"])
        assertEquals(mapOf("build" to "test", "\$rage_tap" to "true"), tap["properties"])
        assertEquals("Home", (tap["screen"] as Map<*, *>)["name"])
        assertEquals("network_error", harness.stored()[2]["type"])
    }

    @Test
    fun outOfRangeValuesAreClampedSoEventsStillConform() {
        val harness = optedIn()
        val long = "😀".repeat(400)
        val nodes = List(40) { ElementNode(long, long, long, long, it * 1_000) }
        val element =
            ElementData(
                "",
                nodes,
                long,
                Double.NaN,
                1e9,
                ElementBounds(-1e9, Double.POSITIVE_INFINITY, -5.0, 1e9),
                Interaction.LONG_PRESS,
            )
        harness.send(Command.Capture(harness.now) { AutocaptureEvent(long, emptyMap(), element) })
        harness.send(
            Command.Capture(harness.now) {
                val data = NetworkData("VERYLONGMETHODNAME!", "/" + "a".repeat(2000), 404, -1.0)
                NetworkErrorEvent("e", emptyMap(), data)
            },
        )

        val events = harness.storedJson()
        assertEquals(2, events.size)
        events.forEach { assertConforms(it) }
        val stored = harness.stored()[0]["element"] as Map<*, *>
        assertEquals("[root]", stored["selector"])
        assertEquals(30, (stored["nodes"] as List<*>).size)
        assertNull(((stored["nodes"] as List<*>)[4] as Map<*, *>)["text"])
    }

    @Test
    fun invalidNetworkErrorsAndNullPayloadsAreDropped() {
        val harness = optedIn()
        listOf(
            NetworkData("GET", "/a", 302, 1.0),
            NetworkData("GET", "/a?x=1", 404, 1.0),
            NetworkData("GET", "//a", 404, 1.0),
            NetworkData("", "/a", 404, 1.0),
            NetworkData("GET", "a", 500, 1.0),
        ).forEach { data -> harness.send(Command.Capture(harness.now) { NetworkErrorEvent("e", emptyMap(), data) }) }
        harness.send(Command.Capture(harness.now) { null })

        assertTrue(harness.storedJson().isEmpty())
    }

    @Test
    fun payloadsAreNotBuiltWhileOptedOut() {
        transport.reply(200, """{"kill_switch":false,"blocked_app_versions":[]}""")
        val harness = CoreHarness(database, transport)
        var built = 0
        harness.send(
            Command.Capture(harness.now) {
                built++
                null
            },
        )

        assertEquals(0, built)
        assertTrue(harness.storedJson().isEmpty())
    }

    private fun element() =
        ElementData(
            "[root]>LinearLayout:eq(0)>Button:eq(1)#pay",
            listOf(
                ElementNode("Button", "pay", "Pay now", "Pay", 1),
                ElementNode("LinearLayout", null, null, null, 0),
            ),
            "checkout.pay",
            12.5,
            8.0,
            ElementBounds(16.0, 120.0, 96.0, 48.0),
            Interaction.TAP,
        )

    private fun network() = NetworkData("POST", "/v1/orders/:id/pay", 503, 120.5)

    private fun assertConforms(json: String) {
        val errors = SpecFiles.errors("conformance/event.json", json)
        assertTrue("$errors\n$json", errors.isEmpty())
    }

    private fun optedIn(): CoreHarness {
        transport.reply(200, """{"kill_switch":false,"blocked_app_versions":[]}""")
        return CoreHarness(database, transport).also { it.send(Command.OptIn) }
    }
}
