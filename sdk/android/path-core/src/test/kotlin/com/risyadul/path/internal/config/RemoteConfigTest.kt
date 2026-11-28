package com.risyadul.path.internal.config

import com.risyadul.path.internal.SpecFiles
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteConfigTest {
    @Test
    fun readsEveryValidSpecFixtureIncludingUnknownFields() {
        val names =
            SpecFiles.dir
                .resolve(
                    "fixtures/valid",
                ).list()
                .orEmpty()
                .filter { it.startsWith("config-response--") }
        assertTrue(names.isNotEmpty())
        for (name in names) {
            assertNotNull(name, RemoteConfig.parse(SpecFiles.fixture("valid/$name")))
        }
        val extra = checkNotNull(RemoteConfig.parse(SpecFiles.fixture("valid/config-response--extra-fields.json")))
        assertFalse(extra.killSwitch)
        assertEquals(setOf("0.9.0"), extra.blockedAppVersions)
        assertTrue(extra.disables("0.9.0"))
        assertFalse(extra.disables("1.0.0"))
    }

    @Test
    fun killSwitchDisablesEveryVersion() {
        val config = checkNotNull(RemoteConfig.parse("""{"kill_switch":true,"blocked_app_versions":[]}"""))
        assertTrue(config.disables("1.0.0"))
    }

    @Test
    fun wronglyTypedFieldsFallBackToDefaults() {
        val config =
            checkNotNull(
                RemoteConfig.parse(
                    """{"kill_switch":"yes","blocked_app_versions":["1.0",2,null,"",{"x":1}],"replay":7}""",
                ),
            )
        assertFalse(config.killSwitch)
        assertEquals(setOf("1.0"), config.blockedAppVersions)
        val empty = checkNotNull(RemoteConfig.parse("{}"))
        assertFalse(empty.disables("1.0"))
        assertFalse(checkNotNull(RemoteConfig.parse("""{"blocked_app_versions":"1.0"}""")).disables("1.0"))
    }

    @Test
    fun nonObjectBodiesAreRejected() {
        assertNull(RemoteConfig.parse(null))
        assertNull(RemoteConfig.parse(""))
        assertNull(RemoteConfig.parse("[]"))
        assertNull(RemoteConfig.parse("<html>captive portal</html>"))
        assertNull(RemoteConfig.parse("""{"kill_switch":true"""))
    }
}
