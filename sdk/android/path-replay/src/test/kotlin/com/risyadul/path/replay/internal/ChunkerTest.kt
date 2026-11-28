package com.risyadul.path.replay.internal

import com.risyadul.path.replay.internal.store.ReplayQueue
import com.risyadul.path.replay.internal.store.ReplayState
import com.risyadul.path.replay.internal.wire.ImageFormat
import com.risyadul.path.replay.internal.wire.ProtoMessage
import com.risyadul.path.replay.internal.wire.ProtoReader
import com.risyadul.path.replay.internal.wire.ReplayContextInfo
import com.risyadul.path.replay.internal.wire.ReplayRecord
import com.risyadul.path.replay.internal.wire.TouchPhase
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File
import java.util.zip.GZIPInputStream

class ChunkerTest {
    @get:Rule
    val folder = TemporaryFolder()

    private val context = ReplayContextInfo("1.0", "1", "Android", "15", "Pixel", "path-android", "0.1.0")
    private val stats = ReplayStats()
    private val dir: File by lazy { folder.newFolder("path-replay") }
    private val queue by lazy { ReplayQueue(File(dir, "queue")) }
    private val state by lazy { ReplayState(dir) }
    private var stored = 0

    private fun chunker(targetBytes: Int = Chunker.TARGET_BYTES) =
        Chunker(queue, state, { context }, stats, { stored++ }, targetBytes = targetBytes)

    private fun frame(
        at: Long,
        size: Int,
    ) = ReplayRecord.Frame(at, ByteArray(size) { it.toByte() }, ImageFormat.WEBP, 10, 20, 1f)

    private fun decodeAll(): List<ProtoMessage> {
        val chunks = ArrayList<ProtoMessage>()
        while (true) {
            val next = queue.oldest() ?: break
            chunks.add(ProtoReader.parse(GZIPInputStream(next.read().inputStream()).readBytes()))
            queue.remove(next)
        }
        return chunks
    }

    private val session = ReplaySession("s-1", "anon-1", null)

    @Test
    fun `records are sorted and each chunk starts with the viewport`() {
        val chunker = chunker()
        chunker.startSession(session)
        chunker.add(ReplayRecord.Viewport(100, 360f, 800f, 0))
        chunker.add(ReplayRecord.Touch(300, TouchPhase.DOWN, 1f, 2f, 0))
        chunker.add(ReplayRecord.Event(200, "e1", "Opened", "track"))
        chunker.close()
        chunker.add(ReplayRecord.Touch(400, TouchPhase.UP, 1f, 2f, 0))
        chunker.close()

        val chunks = decodeAll()
        assertEquals(2, chunks.size)
        assertEquals(listOf(100L, 200L, 300L), chunks[0].messages(9).map { it.varint(1) })
        assertEquals(listOf(0L, 1L), chunks.map { it.varint(5) })
        assertEquals(100L, chunks[0].varint(6))
        assertEquals(300L, chunks[0].varint(7))
        val second = chunks[1].messages(9)
        assertTrue("viewport repeated at chunk start", second[0].has(6))
        assertEquals(400L, second[0].varint(1))
        assertEquals("s-1", chunks[1].string(2))
        assertEquals(2, stored)
    }

    @Test
    fun `a chunk closes at the size target`() {
        val chunker = chunker(targetBytes = 1_000)
        chunker.startSession(session)
        repeat(5) { chunker.add(frame(it.toLong(), 400)) }
        chunker.close()
        val sizes = decodeAll().map { it.messages(9).size }
        assertEquals(listOf(2, 2, 1), sizes)
    }

    @Test
    fun `a chunk closes after thirty seconds`() {
        val chunker = chunker()
        chunker.startSession(session)
        chunker.add(ReplayRecord.Touch(1_000, TouchPhase.DOWN, 0f, 0f, 0))
        chunker.closeIfOlderThan(30_999)
        assertEquals(0, queue.size())
        chunker.closeIfOlderThan(31_000)
        assertEquals(1, queue.size())
    }

    @Test
    fun `chunk index is per session and survives a restart`() {
        val first = chunker()
        first.startSession(session)
        first.add(ReplayRecord.Touch(1, TouchPhase.DOWN, 0f, 0f, 0))
        first.close()
        val restarted = chunker()
        restarted.startSession(session)
        restarted.add(ReplayRecord.Touch(2, TouchPhase.DOWN, 0f, 0f, 0))
        restarted.startSession(ReplaySession("s-2", "anon-1", "user"))
        restarted.add(ReplayRecord.Touch(3, TouchPhase.DOWN, 0f, 0f, 0))
        restarted.close()
        val chunks = decodeAll()
        assertEquals(listOf("s-1" to 0L, "s-1" to 1L, "s-2" to 0L), chunks.map { it.string(2) to it.varint(5) })
        assertEquals("user", chunks[2].string(4))
    }

    @Test
    fun `records without a session are ignored and discard drops the open chunk`() {
        val chunker = chunker()
        chunker.add(ReplayRecord.Touch(1, TouchPhase.DOWN, 0f, 0f, 0))
        chunker.close()
        chunker.startSession(session)
        chunker.add(ReplayRecord.Touch(1, TouchPhase.DOWN, 0f, 0f, 0))
        chunker.discard()
        chunker.close()
        assertEquals(0, queue.size())
    }
}
