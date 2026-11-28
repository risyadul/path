package com.risyadul.path.internal

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test

class PropertySnapshotTest {
    @Test
    fun nullAndEmptyMapsBecomeTheSharedEmptyMap() {
        assertSame(PropertySnapshot.EMPTY, PropertySnapshot.of(null))
        assertSame(PropertySnapshot.EMPTY, PropertySnapshot.of(HashMap<String, Any?>()))
    }

    @Test
    fun copiesStringKeysAndSkipsNullOrNonStringKeys() {
        val source = LinkedHashMap<Any?, Any?>()
        source["a"] = 1
        source[null] = "null key"
        source[7] = "int key"
        source["b"] = null

        val copy = PropertySnapshot.of(source)

        assertEquals(mapOf("a" to 1, "b" to null), copy)
        source["c"] = 3
        assertEquals(2, copy?.size)
    }

    @Test
    fun aMapChangedWhileItIsCopiedIsUnreadable() {
        val changing =
            object : AbstractMap<String, Any?>() {
                override val entries: Set<Map.Entry<String, Any?>>
                    get() = throw ConcurrentModificationException()

                override val size: Int get() = 1
            }
        assertNull(PropertySnapshot.of(changing))
    }
}
