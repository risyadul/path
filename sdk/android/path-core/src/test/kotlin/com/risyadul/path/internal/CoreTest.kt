package com.risyadul.path.internal

import com.risyadul.path.internal.net.FakeTransport
import com.risyadul.path.internal.net.InflightBatch
import com.risyadul.path.internal.store.OptOutMarker
import com.risyadul.path.internal.store.PathDatabase
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment

@RunWith(RobolectricTestRunner::class)
class CoreTest {
    private val context = RuntimeEnvironment.getApplication()
    private val database = PathDatabase(context)
    private val transport = FakeTransport()
    private val marker = OptOutMarker.at(context)

    @After
    fun close() {
        database.close()
    }

    @Test
    fun usersStartOptedOutAndNothingIsRecordedOrSent() {
        val harness = CoreHarness(database, transport)
        harness.track("Ignored")
        harness.screen("Home")
        assertTrue(harness.storedJson().isEmpty())
        assertTrue(transport.requests.isEmpty())
        assertFalse(harness.core.isUploadAllowed())
    }

    @Test
    fun optInFetchesConfigAndRecordsEvents() {
        val harness = optedIn()
        harness.track("Order Created", mapOf("amount" to 12, "paid" to true))

        val event = harness.stored().single()
        assertEquals("Order Created", event["event"])
        assertEquals("track", event["type"])
        assertEquals(mapOf("amount" to "12", "paid" to "true"), event["properties"])
        assertNull(event["user_id"])
        assertEquals("2026-11-28T04:08:00.000Z".substring(0, 10), (event["timestamp"] as String).substring(0, 10))
        assertTrue(
            transport.requests
                .single()
                .url
                .contains("/v1/config?"),
        )
        assertTrue(harness.core.isUploadAllowed())
    }

    @Test
    fun screensSetTheScreenContextOfLaterEvents() {
        val harness = optedIn()
        harness.track("Before Screen")
        harness.screen("Home")
        harness.screen("Detail")
        harness.track("Tapped")

        val screens = harness.stored().map { it["screen"] as Map<*, *> }
        assertEquals(mapOf("name" to "", "seq" to 0L, "previous" to null), screens[0])
        assertEquals(mapOf("name" to "Home", "seq" to 0L, "previous" to null), screens[1])
        assertEquals(mapOf("name" to "Detail", "seq" to 1L, "previous" to "Home"), screens[2])
        assertEquals(screens[2], screens[3])
        assertEquals(listOf("track", "screen", "screen", "track"), harness.stored().map { it["type"] })
        assertEquals("Detail", harness.stored()[2]["event"])
    }

    @Test
    fun sessionsRotateAfterIdleAndRestartTheScreenSequence() {
        val harness = optedIn()
        harness.screen("Home")
        harness.screen("Detail")
        harness.now += 30 * 60 * 1000L + 1
        harness.track("Back Later")

        val (first, _, later) = harness.stored()
        assertNotEquals(first["session_id"], later["session_id"])
        assertEquals(mapOf("name" to "Detail", "seq" to 0L, "previous" to null), later["screen"])
    }

    @Test
    fun identifySetsTheUserIdAndRecordsTraitsOnly() {
        val harness = optedIn()
        harness.send(Command.Register(mapOf("plan" to "pro")))
        harness.send(Command.Identify(harness.now, "user-1", mapOf("email_verified" to true)))
        harness.send(Command.Identify(harness.now, "user-1", null))
        harness.track("After")

        val (identify, after) = harness.stored()
        assertEquals("\$identify", identify["event"])
        assertEquals("identify", identify["type"])
        assertEquals("user-1", identify["user_id"])
        assertEquals(mapOf("email_verified" to "true"), identify["properties"])
        assertEquals("user-1", after["user_id"])
        assertEquals(mapOf("plan" to "pro"), after["properties"])
    }

    @Test
    fun identifyingADifferentUserResetsFirstButKeepsConsent() {
        val harness = optedIn()
        harness.send(Command.Register(mapOf("plan" to "pro")))
        harness.send(Command.Identify(harness.now, "user-a", null))
        harness.screen("Home")
        harness.send(Command.Identify(harness.now, "user-b", mapOf("tier" to "gold")))
        harness.track("After")

        val events = harness.stored()
        val (identifyA, home, identifyB) = events
        val after = events[3]
        assertEquals(identifyA["anonymous_id"], home["anonymous_id"])
        assertNotEquals(home["anonymous_id"], identifyB["anonymous_id"])
        assertNotEquals(device(home)["id"], device(identifyB)["id"])
        assertNotEquals(home["session_id"], identifyB["session_id"])
        assertEquals("user-b", identifyB["user_id"])
        assertEquals(mapOf("tier" to "gold"), identifyB["properties"])
        assertEquals(identifyB["anonymous_id"], after["anonymous_id"])
        assertEquals("user-b", after["user_id"])
        assertEquals(emptyMap<String, String>(), after["properties"])
        assertEquals("", (after["screen"] as Map<*, *>)["name"])
        assertTrue(harness.core.isUploadAllowed())

        transport.reply(200, CONFIG_OK)
        val restarted = CoreHarness(database, transport)
        restarted.track("After Restart")
        assertEquals(after["anonymous_id"], restarted.stored().last()["anonymous_id"])
    }

    @Test
    fun identifyingAfterAnAnonymousStartKeepsTheAnonymousId() {
        val harness = optedIn()
        harness.track("Anonymous")
        harness.send(Command.Identify(harness.now, "user-a", null))

        val (anonymous, identify) = harness.stored()
        assertEquals(anonymous["anonymous_id"], identify["anonymous_id"])
        assertEquals(anonymous["session_id"], identify["session_id"])
    }

    @Test
    fun aliasLinksThePreviousIdentityWithoutChangingTheCurrentOne() {
        val harness = optedIn()
        harness.send(Command.Alias(harness.now, "user-2", null))
        harness.send(Command.Identify(harness.now, "user-2", null))
        harness.send(Command.Alias(harness.now, "user-3", "legacy-7"))
        harness.send(Command.Alias(harness.now, "user-2", null))
        harness.track("After")

        val events = harness.stored()
        val anonymousId = events[0]["anonymous_id"]
        assertEquals("alias", events[0]["type"])
        assertEquals("\$alias", events[0]["event"])
        assertEquals("user-2", events[0]["user_id"])
        assertEquals(anonymousId, events[0]["previous_id"])
        assertEquals("legacy-7", events[2]["previous_id"])
        assertEquals("user-3", events[2]["user_id"])
        assertEquals(4, events.size)
        assertEquals("user-2", events[3]["user_id"])
    }

    @Test
    fun superPropertiesAreMergedAndEventPropertiesWin() {
        val harness = optedIn()
        harness.send(Command.Register(mapOf("plan" to "pro", "region" to "id")))
        harness.send(Command.Unregister("region"))
        harness.track("Bought", mapOf("plan" to "trial", "sku" to "A1"))
        assertEquals(mapOf("plan" to "trial", "sku" to "A1"), harness.stored().single()["properties"])
    }

    @Test
    fun resetRotatesIdentitySessionAndSuperProperties() {
        val harness = optedIn()
        harness.send(Command.Register(mapOf("plan" to "pro")))
        harness.send(Command.Identify(harness.now, "user-1", null))
        harness.screen("Home")
        harness.send(Command.Reset)
        harness.track("After Reset")

        val before = harness.stored()[1]
        val after = harness.stored()[2]
        assertNotEquals(before["anonymous_id"], after["anonymous_id"])
        assertNotEquals(device(before)["id"], device(after)["id"])
        assertNotEquals(before["session_id"], after["session_id"])
        assertNull(after["user_id"])
        assertEquals(emptyMap<String, String>(), after["properties"])
        assertEquals(mapOf("name" to "", "seq" to 0L, "previous" to null), after["screen"])
    }

    @Test
    fun optOutDeletesTheQueueAndIsPersisted() {
        val harness = optedIn()
        harness.track("Queued")
        harness.send(Command.OptOut)
        harness.track("Dropped")
        assertTrue(harness.storedJson().isEmpty())

        val restarted = CoreHarness(database, transport)
        restarted.track("Still Dropped")
        assertTrue(restarted.storedJson().isEmpty())
        assertFalse(restarted.core.isUploadAllowed())
    }

    @Test
    fun optOutWritesTheMarkerAndOptInRemovesIt() {
        val harness = optedIn()
        assertFalse(marker.isPresent)

        harness.send(Command.OptOut)
        assertTrue(marker.isPresent)

        transport.reply(200, CONFIG_OK)
        harness.send(Command.OptIn)
        assertFalse(marker.isPresent)
        assertTrue(harness.core.isUploadAllowed())
    }

    @Test
    fun aMarkerWinsOverADatabaseThatStillSaysOptedIn() {
        val harness = optedIn()
        harness.track("Queued")
        // The opt-out reached the marker but not the database.
        marker.set(true)

        val restarted = CoreHarness(database, transport)
        restarted.track("Dropped")

        assertFalse(restarted.core.isUploadAllowed())
        assertFalse(restarted.core.isRecording)
        assertTrue(restarted.storedJson().isEmpty())
        assertEquals("0", database.kvGet("consent.opted_in"))
    }

    @Test
    fun aSuccessfulConfigFetchResumesUploadsPausedByAnAuthError() {
        val harness = optedIn()
        harness.track("Kept")
        transport.reply(401)
        assertNull(harness.scheduler.flushTask())
        assertNull(harness.scheduler.flushTask())
        assertEquals(2, transport.requests.size)

        transport.reply(401)
        harness.now += 60 * 60 * 1000L
        harness.send(Command.Foreground(harness.now, true))
        assertNull(harness.scheduler.flushTask())
        assertEquals(3, transport.requests.size)

        transport.reply(200, CONFIG_OK)
        harness.now += 60 * 60 * 1000L
        harness.send(Command.Foreground(harness.now, true))
        transport.replyStatuses("accepted")
        assertNull(harness.scheduler.flushTask())
        assertTrue(harness.storedJson().isEmpty())
    }

    @Test
    fun optOutClearsTheInflightBatchAndCancelsTheRetry() {
        val harness = optedIn()
        harness.track("Retried")
        transport.reply(503)
        assertTrue(checkNotNull(harness.scheduler.flushTask()) >= 0L)

        harness.send(Command.OptOut)
        assertEquals(1, harness.scheduler.retryCancels)
        assertNull(database.kvGet(InflightBatch.KEY))
    }

    @Test
    fun aFullDiskDropsOnlyThatEvent() {
        val harness = optedIn()
        harness.track("Small")
        val db = database.writableDatabase
        db.disableWriteAheadLogging()
        db.setMaximumSize(1)
        harness.track(
            "Large",
            mapOf("blob" to "x".repeat(250)).plus((0 until 200).associate { "k$it" to "v".repeat(250) }),
        )

        assertEquals(listOf("Small"), harness.stored().map { it["event"] })
        assertFalse(KillSwitch.isTripped)
    }

    @Test
    fun identityAndSessionSurviveARestart() {
        val harness = optedIn()
        harness.send(Command.Identify(harness.now, "user-1", null))
        harness.screen("Home")
        transport.reply(200, CONFIG_OK)
        val restarted = CoreHarness(database, transport)
        restarted.now = harness.now + 60_000
        restarted.track("After Restart")

        val (identify, home, after) = restarted.stored()
        assertEquals(identify["anonymous_id"], after["anonymous_id"])
        assertEquals(home["session_id"], after["session_id"])
        assertEquals("user-1", after["user_id"])
        assertEquals("Home", (after["screen"] as Map<*, *>)["name"])
    }

    @Test
    fun remoteKillSwitchStopsCaptureAndUploads() {
        transport.reply(200, """{"kill_switch":true,"blocked_app_versions":[]}""", mapOf("ETag" to "\"k\""))
        val harness = CoreHarness(database, transport)
        harness.send(Command.OptIn)
        harness.track("Dropped")
        assertTrue(harness.storedJson().isEmpty())
        assertFalse(harness.core.isUploadAllowed())

        transport.reply(304, null, mapOf("ETag" to "\"k\""))
        val restarted = CoreHarness(database, transport)
        restarted.track("Dropped After Restart")
        assertTrue(restarted.storedJson().isEmpty())
        assertEquals("\"k\"", transport.requests.last().headers["If-None-Match"])
    }

    @Test
    fun blockedAppVersionsStopCaptureOnlyForThatVersion() {
        transport.reply(200, """{"kill_switch":false,"blocked_app_versions":["1.2.0"]}""")
        val blocked = CoreHarness(database, transport)
        blocked.send(Command.OptIn)
        blocked.track("Dropped")
        assertTrue(blocked.storedJson().isEmpty())

        transport.reply(200, """{"kill_switch":false,"blocked_app_versions":["1.2.0"]}""")
        val updated = CoreHarness(database, transport, appVersion = "1.3.0")
        updated.track("Kept")
        assertEquals(1, updated.storedJson().size)
    }

    @Test
    fun everyFlushAtEventsRequestsAFlushAndBackgroundFlushesToo() {
        val harness = optedIn()
        val initial = harness.scheduler.flushRequests
        repeat(3) { harness.track("E$it") }
        assertEquals(initial + 1, harness.scheduler.flushRequests)

        harness.send(Command.Foreground(harness.now, true))
        assertTrue(harness.scheduler.isPeriodic)
        harness.send(Command.Foreground(harness.now, false))
        assertFalse(harness.scheduler.isPeriodic)
        assertEquals(initial + 2, harness.scheduler.flushRequests)
    }

    @Test
    fun emptyNamesAreIgnoredAndLongStringsAreTruncated() {
        val harness = optedIn()
        harness.track("")
        harness.screen("")
        harness.send(Command.Identify(harness.now, "", null))
        harness.track("e".repeat(300), mapOf("k".repeat(300) to "v".repeat(300)))

        val event = harness.stored().single()
        assertEquals("e".repeat(255), event["event"])
        assertEquals(mapOf("k".repeat(255) to "v".repeat(255)), event["properties"])
    }

    private fun optedIn(): CoreHarness {
        transport.reply(200, CONFIG_OK, mapOf("ETag" to "\"v1\""))
        return CoreHarness(database, transport).also { it.send(Command.OptIn) }
    }

    private fun device(event: Map<*, *>): Map<*, *> = (event["context"] as Map<*, *>)["device"] as Map<*, *>

    private companion object {
        const val CONFIG_OK =
            """{"kill_switch":false,"blocked_app_versions":[],""" +
                """"replay":{"enabled":false,"sample_rate":0,"max_fps":1,""" +
                """"quality_wifi":"low","quality_cellular":"low","cellular_allowed":false},"masking_rules":[]}"""
    }
}
