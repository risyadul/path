package com.risyadul.path.internal

import com.risyadul.path.internal.event.DynamicContext
import com.risyadul.path.internal.net.FakeTransport
import com.risyadul.path.internal.store.PathDatabase
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment

/** Validates events and batches produced by the SDK against spec/schema/v1/conformance. */
@RunWith(RobolectricTestRunner::class)
class ConformanceTest {
    private val database = PathDatabase(RuntimeEnvironment.getApplication())
    private val transport = FakeTransport()

    @After
    fun close() {
        database.close()
    }

    @Test
    fun theValidatorRejectsKnownBadFixturesAndAcceptsGoodOnes() {
        assertTrue(SpecFiles.errors("conformance/event.json", SpecFiles.fixture("valid/event--track.json")).isEmpty())
        assertTrue(
            SpecFiles
                .errors(
                    "conformance/event.json",
                    SpecFiles.fixture("invalid/event--event-id-not-v7.json"),
                ).isNotEmpty(),
        )
        assertTrue(
            SpecFiles
                .errors(
                    "conformance/event.json",
                    SpecFiles.fixture("forward-compatible/event--unknown-context-field.json"),
                ).isNotEmpty(),
        )
        assertTrue(
            SpecFiles
                .errors(
                    "conformance/event.json",
                    SpecFiles.fixture("invalid/event--timestamp-lowercase-z.json"),
                ).isNotEmpty(),
        )
    }

    @Test
    fun everyProducedEventTypeConforms() {
        val harness = optedIn()
        harness.track("Order Created", mapOf("amount" to 12.5, "count" to 3L, "ok" to false))
        harness.screen("Home")
        harness.send(Command.Identify(harness.now, "user-1", mapOf("plan" to "pro")))
        harness.send(Command.Alias(harness.now, "user-2", null))
        harness.send(Command.Alias(harness.now, "user-3", "user-2"))
        harness.screen("Detail")
        harness.track("No Properties")

        val events = harness.storedJson()
        assertEquals(7, events.size)
        events.forEach(::assertConforms)
    }

    @Test
    fun stringsAtAndBeyondTheLimitsConformAfterTruncation() {
        val harness = optedIn()
        val emoji = "😀"
        val long = emoji.repeat(300)
        val tricky = "quote\" slash\\ newline\n tab\t nul\u0000 sep "
        harness.send(Command.Register((0 until 300).associate { "super_$it" to it }))
        harness.screen(long)
        harness.track(long, mapOf(long to long, tricky to tricky, "${emoji}x" to "${emoji}y"))
        harness.send(Command.Identify(harness.now, long, mapOf(long to long)))
        harness.send(Command.Alias(harness.now, tricky + long, long + "x"))
        harness.dynamic = DynamicContext(-1.0, Double.NaN, 0.0, long, long, long)
        harness.track(tricky)

        val events = harness.storedJson()
        assertEquals(5, events.size)
        events.forEach(::assertConforms)
        val track = harness.stored()[1]
        assertEquals(254, (track["properties"] as Map<*, *>).size)
    }

    @Test
    fun anUploadedBatchConformsToTheEnvelopeSchema() {
        val harness = optedIn()
        harness.screen("Home")
        harness.track("Tapped", mapOf("button" to "pay"))
        harness.send(Command.Identify(harness.now, "user-1", null))
        transport.replyStatuses("accepted", "accepted", "accepted")

        assertEquals(null, harness.uploader.flush { true })

        val body = FakeTransport.body(transport.requests.last())
        assertEquals(emptyList<String>(), SpecFiles.errors("conformance/batch-request.json", body))
    }

    private fun assertConforms(json: String) {
        val errors = SpecFiles.errors("conformance/event.json", json)
        assertTrue("$errors\n$json", errors.isEmpty())
    }

    private fun optedIn(): CoreHarness {
        transport.reply(200, """{"kill_switch":false,"blocked_app_versions":[]}""")
        return CoreHarness(database, transport).also { it.send(Command.OptIn) }
    }
}
