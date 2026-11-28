package com.risyadul.path

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PathConfigTest {
    @Test
    fun requiresAWriteKeyAndAnHttpEndpointWithAHost() {
        assertTrue(PathConfig("wk", "https://path.example.com").isValid)
        assertTrue(PathConfig("wk", "http://10.0.2.2:18080/").isValid)
        assertFalse(PathConfig(" ", "https://path.example.com").isValid)
        assertFalse(PathConfig("wk", "https://").isValid)
        assertFalse(PathConfig("wk", "http:///").isValid)
        assertFalse(PathConfig("wk", "ftp://path.example.com").isValid)
        assertFalse(PathConfig("wk", "path.example.com").isValid)
        assertFalse(PathConfig(null, "https://path.example.com").isValid)
        assertFalse(PathConfig("wk", null).isValid)
    }

    @Test
    fun toStringNeverContainsTheWriteKey() {
        assertFalse(PathConfig("wk_secret", "https://path.example.com").toString().contains("wk_secret"))
    }
}
