package com.risyadul.path.internal.store

import com.risyadul.path.internal.Limits
import com.risyadul.path.internal.event.Identity
import com.risyadul.path.internal.event.ScreenState
import com.risyadul.path.internal.event.Session
import com.risyadul.path.internal.json.JsonFormatException
import com.risyadul.path.internal.json.JsonReader
import com.risyadul.path.internal.json.JsonWriter

internal class StoredIdentity(
    val anonymousId: String?,
    val deviceId: String?,
    val userId: String?,
)

/** Typed access to the persisted SDK state in the key-value table. Worker thread only. */
internal class StateStore(
    private val database: PathDatabase,
) {
    fun identity(): StoredIdentity =
        StoredIdentity(database.kvGet(ANONYMOUS_ID), database.kvGet(DEVICE_ID), database.kvGet(USER_ID))

    fun identityEntries(identity: Identity): Map<String, String?> =
        mapOf(ANONYMOUS_ID to identity.anonymousId, DEVICE_ID to identity.deviceId, USER_ID to identity.userId)

    fun isOptedIn(): Boolean = database.kvGet(OPTED_IN) == "1"

    fun optInEntry(isOptedIn: Boolean): Map<String, String?> = mapOf(OPTED_IN to if (isOptedIn) "1" else "0")

    fun session(): Session? {
        val id = database.kvGet(SESSION_ID) ?: return null
        val started = database.kvGet(SESSION_STARTED_AT)?.toLongOrNull() ?: return null
        val last = database.kvGet(SESSION_LAST_ACTIVITY_AT)?.toLongOrNull() ?: return null
        return Session(id, started, last)
    }

    fun screen(): ScreenState = ScreenState.decode(database.kvGet(SCREEN))

    fun sessionEntries(
        session: Session?,
        screen: ScreenState,
    ): Map<String, String?> =
        mapOf(
            SESSION_ID to session?.id,
            SESSION_STARTED_AT to session?.startedAt?.toString(),
            SESSION_LAST_ACTIVITY_AT to session?.lastActivityAt?.toString(),
            SCREEN to screen.encode(),
        )

    fun superProperties(): Map<String, String> {
        val parsed =
            try {
                database.kvGet(SUPER_PROPERTIES)?.let { JsonReader.parse(it) } as? Map<*, *>
            } catch (_: JsonFormatException) {
                null
            } ?: return emptyMap()
        val result = LinkedHashMap<String, String>()
        parsed.forEach { (key, value) -> if (key is String && value is String) result[key] = value }
        return Limits.properties(result)
    }

    fun superPropertiesEntry(properties: Map<String, String>): Map<String, String?> =
        mapOf(SUPER_PROPERTIES to if (properties.isEmpty()) null else JsonWriter().stringMap(properties).toString())

    fun write(entries: Map<String, String?>) {
        database.kvPut(entries)
    }

    private companion object {
        const val ANONYMOUS_ID = "identity.anonymous_id"
        const val DEVICE_ID = "identity.device_id"
        const val USER_ID = "identity.user_id"
        const val OPTED_IN = "consent.opted_in"
        const val SESSION_ID = "session.id"
        const val SESSION_STARTED_AT = "session.started_at"
        const val SESSION_LAST_ACTIVITY_AT = "session.last_activity_at"
        const val SCREEN = "screen.state"
        const val SUPER_PROPERTIES = "super_properties"
    }
}
