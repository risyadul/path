package com.risyadul.path.replay.internal.wire

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import java.io.File
import java.util.concurrent.TimeUnit

class ReplayEncoderTest {
    private val context =
        ReplayContextInfo("1.2.3", "45", "Android", "15", "22071212AG", "path-android", "0.1.0")

    private val header =
        ChunkHeader(
            sessionId = "0193a1b2-0000-7000-8000-000000000001",
            anonymousId = "0193a1b2-0000-7000-8000-000000000002",
            userId = "user-42",
            chunkIndex = 7,
            startedAtMs = 1_764_000_000_000L,
            endedAtMs = 1_764_000_001_500L,
            context = context,
        )

    private val image = ByteArray(300) { (it * 7).toByte() }

    private val records =
        listOf(
            ReplayRecord.Viewport(1_764_000_000_000L, 392.7f, 850.9f, 0),
            ReplayRecord.Frame(1_764_000_000_010L, image, ImageFormat.WEBP, 360, 780, 0.9167f),
            ReplayRecord.Touch(1_764_000_000_500L, TouchPhase.DOWN, 12.5f, 640.25f, 0),
            ReplayRecord.Screen(1_764_000_001_000L, "Checkout", 3),
            ReplayRecord.Event(1_764_000_001_500L, "0193a1b2-0000-7000-8000-00000000000e", "\$tap", "autocapture"),
            ReplayRecord.Frame(1_764_000_001_500L, ByteArray(0), ImageFormat.UNSPECIFIED, 0, 0, 0f),
        )

    @Test
    fun `chunk round-trips through a protobuf decoder`() {
        val chunk = ProtoReader.parse(ReplayEncoder.encodeChunk(header, records))

        assertEquals(1L, chunk.varint(1))
        assertEquals(header.sessionId, chunk.string(2))
        assertEquals(header.anonymousId, chunk.string(3))
        assertEquals("user-42", chunk.string(4))
        assertEquals(7L, chunk.varint(5))
        assertEquals(header.startedAtMs, chunk.varint(6))
        assertEquals(header.endedAtMs, chunk.varint(7))
        val ctx = checkNotNull(chunk.message(8))
        val expected = listOf("1.2.3", "45", "Android", "15", "22071212AG", "path-android", "0.1.0")
        assertEquals(expected, (1..7).map(ctx::string))

        val decoded = chunk.messages(9)
        assertEquals(records.size, decoded.size)
        decoded.zip(records).forEach { (record, expected) -> assertEquals(expected.atMs, record.varint(1)) }

        val viewport = checkNotNull(decoded[0].message(6))
        assertEquals(392.7f, viewport.float(1))
        assertEquals(850.9f, viewport.float(2))
        assertFalse(viewport.has(3))

        val frame = checkNotNull(decoded[1].message(2))
        assertArrayEquals(image, frame.bytes(1))
        assertEquals(ImageFormat.WEBP.toLong(), frame.varint(2))
        assertEquals(360L, frame.varint(3))
        assertEquals(780L, frame.varint(4))
        assertEquals(0.9167f, frame.float(5))

        val touch = checkNotNull(decoded[2].message(3))
        assertEquals(TouchPhase.DOWN.toLong(), touch.varint(1))
        assertEquals(12.5f, touch.float(2))
        assertEquals(640.25f, touch.float(3))

        val screen = checkNotNull(decoded[3].message(4))
        assertEquals("Checkout", screen.string(1))
        assertEquals(3L, screen.varint(2))

        val event = checkNotNull(decoded[4].message(5))
        assertEquals("\$tap", event.string(2))
        assertEquals("autocapture", event.string(3))

        // The secure placeholder keeps its oneof member even though every field is a default.
        assertTrue(decoded[5].has(2))
        assertEquals(0, checkNotNull(decoded[5].bytes(2)).size)
    }

    @Test
    fun `defaults are omitted and negative int64 uses ten bytes`() {
        val writer = ProtoWriter()
        writer.uint32(1, 0)
        writer.string(2, "")
        writer.string(3, null)
        writer.float(4, 0f)
        assertEquals(0, writer.size)

        writer.int64(6, -1L)
        val bytes = writer.toByteArray()
        assertEquals(11, bytes.size)
        assertEquals(-1L, ProtoReader.parse(bytes).varint(6))
    }

    @Test
    fun `utf8 strings and large varints encode exactly`() {
        val writer = ProtoWriter(16)
        writer.string(2, "Bayar ✓ 🚚")
        writer.uint64(5, Long.MAX_VALUE)
        writer.uint32(1, -1)
        val parsed = ProtoReader.parse(writer.toByteArray())
        assertEquals("Bayar ✓ 🚚", parsed.string(2))
        assertEquals(Long.MAX_VALUE, parsed.varint(5))
        assertEquals(0xFFFFFFFFL, parsed.varint(1))
    }

    private fun runs(protoc: File): Boolean =
        runCatching {
            val process = ProcessBuilder(protoc.path, "--version").redirectErrorStream(true).start()
            process.inputStream.readBytes()
            process.waitFor(10, TimeUnit.SECONDS) && process.exitValue() == 0
        }.getOrDefault(false)

    /** Cross-checks with protoc against spec/replay/v1/replay.proto; skipped when protoc is absent. */
    @Test
    fun `protoc decodes the chunk with the committed schema`() {
        val protoc =
            listOf("/opt/homebrew/bin/protoc", "/usr/local/bin/protoc", "/usr/bin/protoc")
                .map(::File)
                .firstOrNull { it.canExecute() && runs(it) }
        assumeTrue("protoc not installed or not runnable", protoc != null)
        val specDir = File(checkNotNull(System.getProperty("path.specDir")), "replay/v1")
        val process =
            ProcessBuilder(
                checkNotNull(protoc).path,
                "--proto_path=${specDir.path}",
                "--decode=path.replay.v1.ReplayChunk",
                "replay.proto",
            ).redirectErrorStream(true).start()
        process.outputStream.use { it.write(ReplayEncoder.encodeChunk(header, records)) }
        val output = process.inputStream.bufferedReader().readText()
        assertTrue(process.waitFor(30, TimeUnit.SECONDS))
        assertEquals(output, 0, process.exitValue())
        assertTrue(output, output.contains("session_id: \"${header.sessionId}\""))
        assertTrue(output, output.contains("chunk_index: 7"))
        assertTrue(output, output.contains("format: IMAGE_FORMAT_WEBP"))
        assertTrue(output, output.contains("phase: PHASE_DOWN"))
        assertTrue(output, output.contains("name: \"Checkout\""))
        assertTrue(output, output.contains("type: \"autocapture\""))
        assertTrue(output, output.contains("sdk_name: \"path-android\""))
        assertEquals(output, records.size, Regex("(?m)^records \\{").findAll(output).count())
    }
}
