package com.risyadul.path.internal.store

import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment

@RunWith(RobolectricTestRunner::class)
class EventStoreTest {
    private val context = RuntimeEnvironment.getApplication()
    private val database = PathDatabase(context)

    @After
    fun close() {
        database.close()
    }

    @Test
    fun databaseLivesInTheNoBackupDataDirectoryNotTheCache() {
        val path = PathDatabase.defaultPath(context)
        assertTrue(path.startsWith(context.noBackupFilesDir.absolutePath))
        assertTrue(!path.startsWith(context.cacheDir.absolutePath))
    }

    @Test
    fun returnsOldestRowsFirstWithinCountAndByteLimits() {
        val store = EventStore(database)
        repeat(5) { store.append(T0 + it, json(it, 100)) }

        assertEquals(listOf(0, 1, 2), store.oldest(3, Long.MAX_VALUE).map { index(it.json) })
        assertEquals(listOf(0, 1), store.oldest(10, 250).map { index(it.json) })
        assertEquals(1, store.oldest(10, 1).size)
        assertEquals(500L, store.bytes())
    }

    @Test
    fun deletesOnlyTheGivenRows() {
        val store = EventStore(database)
        repeat(4) { store.append(T0, json(it, 40)) }
        val rows = store.oldest(4, Long.MAX_VALUE)
        store.delete(listOf(rows[1].id, rows[3].id))
        assertEquals(listOf(0, 2), store.oldest(4, Long.MAX_VALUE).map { index(it.json) })
        store.clear()
        assertEquals(0L, store.count())
    }

    @Test
    fun countCapDropsTheOldestRows() {
        val store = EventStore(database, QueueLimits(maxCount = 3))
        var dropped = 0
        repeat(5) { dropped += store.append(T0 + it, json(it, 40)) }
        assertEquals(2, dropped)
        assertEquals(listOf(2, 3, 4), store.oldest(10, Long.MAX_VALUE).map { index(it.json) })
    }

    @Test
    fun byteCapDropsTheOldestRows() {
        val store = EventStore(database, QueueLimits(maxBytes = 350))
        repeat(5) { store.append(T0 + it, json(it, 100)) }
        assertEquals(listOf(2, 3, 4), store.oldest(10, Long.MAX_VALUE).map { index(it.json) })
        assertTrue(store.bytes() <= 350)
    }

    @Test
    fun ageCapDropsRowsOlderThanSevenDays() {
        val store = EventStore(database)
        store.append(T0, json(0, 40))
        store.append(T0 + DAY, json(1, 40))
        assertEquals(1, store.enforceCaps(T0 + 7 * DAY + 1))
        assertEquals(listOf(1), store.oldest(10, Long.MAX_VALUE).map { index(it.json) })
    }

    @Test
    fun appendRunsTheAgeTrimAtMostHourly() {
        val store = EventStore(database)
        store.append(T0, json(0, 40))
        store.append(T0 + 7 * DAY + 2, json(1, 40))
        assertEquals(listOf(1), store.oldest(10, Long.MAX_VALUE).map { index(it.json) })
    }

    @Test
    fun sizesCountUtf8Bytes() {
        assertEquals(1, EventStore.utf8Length("a"))
        assertEquals(2, EventStore.utf8Length("é"))
        assertEquals(3, EventStore.utf8Length("€"))
        assertEquals(4, EventStore.utf8Length("😀"))
        assertEquals(3, EventStore.utf8Length("\uD83D"))
    }

    @Test
    fun queueSurvivesReopeningTheDatabase() {
        EventStore(database).append(T0, json(7, 40))
        database.close()
        val reopened = PathDatabase(context)
        assertEquals(listOf(7), EventStore(reopened).oldest(10, Long.MAX_VALUE).map { index(it.json) })
        reopened.close()
    }

    private fun json(
        index: Int,
        size: Int,
    ): String {
        val prefix = "{\"i\":$index,\"p\":\""
        return prefix + "x".repeat(size - prefix.length - 2) + "\"}"
    }

    private fun index(json: String): Int = json.substringAfter("\"i\":").substringBefore(',').toInt()

    private companion object {
        const val T0 = 1_795_838_880_000L
        const val DAY = 24 * 60 * 60 * 1000L
    }
}
