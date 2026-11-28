package com.risyadul.path.internal.capture

import com.risyadul.path.internal.Command
import com.risyadul.path.internal.CoreHarness
import com.risyadul.path.internal.net.FakeTransport
import com.risyadul.path.internal.store.PathDatabase
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment

@RunWith(RobolectricTestRunner::class)
class ReplayBridgeTest {
    private val database = PathDatabase(RuntimeEnvironment.getApplication())
    private val transport = FakeTransport()
    private val events = ArrayList<ReplayBridge.RecordedEvent>()
    private val configs = ArrayList<String>()
    private var cleared = 0

    private val listener =
        object : ReplayBridge.Listener {
            override fun onEvent(event: ReplayBridge.RecordedEvent) {
                events.add(event)
            }

            override fun onConfig(body: String) {
                configs.add(body)
            }

            override fun onIdentityCleared() {
                cleared++
            }
        }

    @After
    fun tearDown() {
        ReplayBridge.resetForTest()
        database.close()
    }

    @Test
    fun `recorded events, config and identity changes reach the replay listener`() {
        ReplayBridge.setListener(listener)
        transport.reply(200, CONFIG)
        val harness = CoreHarness(database, transport)
        harness.track("Ignored while opted out")
        assertTrue(events.isEmpty())

        harness.send(Command.OptIn)
        assertEquals(listOf(CONFIG), configs)
        harness.screen("Checkout")
        harness.track("Paid")

        assertEquals(listOf("screen", "track"), events.map { it.type })
        val paid = events.last()
        assertEquals("Paid", paid.name)
        assertEquals("Checkout", paid.screenName)
        assertEquals(0L, paid.screenSeq)
        assertEquals(events.first().sessionId, paid.sessionId)
        assertEquals(CoreHarness.T0, paid.at)
        assertTrue(paid.eventId.isNotEmpty() && paid.anonymousId.isNotEmpty())

        harness.send(Command.Reset)
        harness.send(Command.OptOut)
        assertEquals(2, cleared)
    }

    private companion object {
        const val CONFIG =
            """{"kill_switch":false,"blocked_app_versions":[],""" +
                """"replay":{"enabled":true,"sample_rate":1,"max_fps":1,""" +
                """"quality_wifi":"low","quality_cellular":"low","cellular_allowed":false},"masking_rules":[]}"""
    }
}
