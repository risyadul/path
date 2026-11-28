package com.risyadul.path.replay.internal.store

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File

class ReplayQueueTest {
    @get:Rule
    val folder = TemporaryFolder()

    @Test
    fun `chunks come out oldest first and survive a reload`() {
        val dir = folder.newFolder()
        val queue = ReplayQueue(dir)
        queue.enqueue(byteArrayOf(1))
        queue.enqueue(byteArrayOf(2, 2))
        val reloaded = ReplayQueue(dir)
        assertEquals(2, reloaded.size())
        assertEquals(3L, reloaded.bytes())
        val first = checkNotNull(reloaded.oldest())
        assertArrayEquals(byteArrayOf(1), first.read())
        reloaded.remove(first)
        reloaded.enqueue(byteArrayOf(3))
        assertArrayEquals(byteArrayOf(2, 2), checkNotNull(reloaded.oldest()).read())
    }

    @Test
    fun `the byte cap drops the oldest chunks`() {
        val queue = ReplayQueue(folder.newFolder(), maxBytes = 25)
        repeat(3) { queue.enqueue(ByteArray(10) { _ -> it.toByte() }) }
        assertEquals(2, queue.size())
        assertTrue(queue.bytes() <= 25)
        assertArrayEquals(ByteArray(10) { 1 }, checkNotNull(queue.oldest()).read())
    }

    @Test
    fun `stray temp files are removed and clear deletes everything`() {
        val dir = folder.newFolder()
        File(dir, "0000000000000000001.pb.gz.tmp").writeBytes(byteArrayOf(9))
        val queue = ReplayQueue(dir)
        queue.enqueue(byteArrayOf(1))
        assertFalse(File(dir, "0000000000000000001.pb.gz.tmp").exists())
        queue.clear()
        assertNull(queue.oldest())
        assertEquals(0, dir.listFiles()?.size ?: 0)
    }

    @Test
    fun `replay state keeps consent and chunk index per session`() {
        val dir = folder.newFolder()
        val state = ReplayState(dir)
        assertFalse(state.isOptedIn())
        state.setOptedIn(true)
        state.saveNextChunkIndex("s-1", 4)
        val reloaded = ReplayState(dir)
        assertTrue(reloaded.isOptedIn())
        assertEquals(4L, reloaded.nextChunkIndex("s-1"))
        assertEquals(0L, reloaded.nextChunkIndex("s-2"))
    }
}
