package com.risyadul.path.internal

import com.risyadul.path.internal.capture.CaptureJson
import com.risyadul.path.internal.capture.ReplayBridge
import com.risyadul.path.internal.config.ConfigFetcher
import com.risyadul.path.internal.event.DeviceInfo
import com.risyadul.path.internal.event.DynamicContext
import com.risyadul.path.internal.event.EventData
import com.risyadul.path.internal.event.EventSerializer
import com.risyadul.path.internal.event.EventType
import com.risyadul.path.internal.event.Identity
import com.risyadul.path.internal.event.ScreenState
import com.risyadul.path.internal.event.Session
import com.risyadul.path.internal.event.SessionPolicy
import com.risyadul.path.internal.json.JsonWriter
import com.risyadul.path.internal.net.BatchUploader
import com.risyadul.path.internal.store.EventStore
import com.risyadul.path.internal.store.OptOutMarker
import com.risyadul.path.internal.store.PathDatabase
import com.risyadul.path.internal.store.StateStore

@Suppress("LongParameterList") // Parameter object for Core's collaborators.
internal class CoreParts(
    val database: PathDatabase,
    val events: EventStore,
    val uploader: BatchUploader,
    val config: ConfigFetcher,
    val scheduler: FlushScheduler,
    val device: DeviceInfo,
    val dynamicContext: () -> DynamicContext,
    val isNetworkConnected: () -> Boolean,
    val uuid: Uuid7,
    val clock: () -> Long,
    val sdkName: String,
    val sdkVersion: String,
    val flushAtEvents: Int,
    val optOutMarker: OptOutMarker,
)

/**
 * The SDK state machine. Every method except [isUploadAllowed] runs on the worker thread; the
 * upload thread reads the two volatile gates through [isUploadAllowed].
 */
@Suppress("TooManyFunctions") // One handler per command.
internal class Core(
    private val parts: CoreParts,
) {
    private val state = StateStore(parts.database)
    private val serializer = EventSerializer(parts.device, parts.sdkName, parts.sdkVersion)
    private val sessionPolicy = SessionPolicy(parts.uuid)

    @Volatile
    private var isOptedIn = false

    @Volatile
    private var isRemoteDisabled = false

    @Volatile
    private var lastConfigAt = Long.MIN_VALUE / 2

    private lateinit var identity: Identity
    private var superProperties: Map<String, String> = emptyMap()
    private var session: Session? = null
    private var screen: ScreenState = ScreenState.NONE
    private var sinceFlush = 0

    fun start() {
        // Read before anything else: an opt-out may have reached the marker but not the database.
        val isMarkedOptedOut = parts.optOutMarker.isPresent
        val now = parts.clock()
        loadIdentity(now)
        isOptedIn = state.isOptedIn()
        if (isMarkedOptedOut && isOptedIn) optOut()
        superProperties = state.superProperties()
        session = state.session()
        screen = state.screen()
        isRemoteDisabled = parts.config.cached()?.disables(parts.device.appVersion) == true
        parts.events.enforceCaps(now)
        parts.scheduler.flushTask = { parts.uploader.flush(::isUploadAllowed) }
        if (isOptedIn) {
            refreshConfig(now)
            parts.scheduler.requestFlush()
        }
    }

    /** Read from any thread by capture modules before they spend main-thread time. */
    val isRecording: Boolean get() = isOptedIn && !isRemoteDisabled

    fun isUploadAllowed(): Boolean = isOptedIn && !isRemoteDisabled && parts.isNetworkConnected()

    /** Handles one call; a full disk drops that call instead of tripping the kill switch. */
    fun handle(command: Command) {
        Storage.dropWhenFull { dispatch(command) }
    }

    private fun dispatch(command: Command) {
        when (command) {
            is Command.Track -> track(command)
            is Command.Screen -> screen(command)
            is Command.Identify -> identify(command)
            is Command.Alias -> alias(command)
            is Command.Register -> register(command.properties)
            is Command.Unregister -> unregister(command.name)
            is Command.Foreground -> foreground(command)
            is Command.Capture -> capture(command)
            Command.Reset -> reset(parts.clock())
            Command.OptIn -> optIn()
            Command.OptOut -> optOut()
            Command.Flush -> parts.scheduler.requestFlush()
            Command.NetworkAvailable ->
                parts.scheduler.execute {
                    parts.uploader.onNetworkAvailable()
                    parts.scheduler.requestFlush()
                }
        }
    }

    private fun track(command: Command.Track) {
        val name = Limits.truncate(command.name)
        if (name.isEmpty()) return debugDrop("empty event name")
        if (!beginEvent(command.at)) return
        emit(EventType.TRACK, name, command.at, Limits.eventProperties(superProperties, command.properties))
    }

    private fun screen(command: Command.Screen) {
        val name = Limits.truncate(command.name)
        if (name.isEmpty()) return debugDrop("empty screen name")
        val isRecording = beginEvent(command.at)
        screen = screen.next(name)
        if (isRecording) {
            emit(EventType.SCREEN, name, command.at, Limits.eventProperties(superProperties, command.properties))
        } else {
            state.write(state.sessionEntries(session, screen))
        }
    }

    private fun identify(command: Command.Identify) {
        val userId = Limits.truncate(command.userId)
        if (userId.isEmpty()) return debugDrop("empty user id")
        val traits = Limits.properties(command.traits)
        if (userId == identity.userId && traits.isEmpty()) return
        // A different user must not inherit the previous user's anonymous history.
        if (identity.userId != null && identity.userId != userId) reset(command.at)
        identity = Identity(identity.anonymousId, identity.deviceId, userId)
        state.write(state.identityEntries(identity))
        if (beginEvent(command.at)) emit(EventType.IDENTIFY, IDENTIFY_EVENT, command.at, traits)
    }

    private fun alias(command: Command.Alias) {
        val userId = Limits.truncate(command.userId)
        val previousId = Limits.truncate(command.previousId ?: identity.userId ?: identity.anonymousId)
        if (userId.isEmpty() || previousId.isEmpty() || userId == previousId) return debugDrop("invalid alias")
        if (beginEvent(
                command.at,
            )
        ) {
            emit(EventType.ALIAS, ALIAS_EVENT, command.at, emptyMap(), AliasIds(userId, previousId))
        }
    }

    private fun capture(command: Command.Capture) {
        val event = (if (isRecording) command.payload.build() else null) ?: return
        val name = Limits.truncate(event.name)
        val writeExtra = CaptureJson.writerFor(event)
        if (name.isEmpty() || writeExtra == null) return debugDrop("invalid captured event")
        if (beginEvent(command.at)) {
            val properties = Limits.properties(superProperties, event.properties)
            emit(CaptureJson.typeOf(event), name, command.at, properties, writeExtra = writeExtra)
        }
    }

    private fun register(properties: Map<String, Any?>) {
        superProperties = Limits.properties(superProperties, properties)
        state.write(state.superPropertiesEntry(superProperties))
    }

    private fun unregister(name: String) {
        val key = Limits.truncate(name)
        if (key !in superProperties) return
        superProperties = superProperties.filterKeys { it != key }
        state.write(state.superPropertiesEntry(superProperties))
    }

    private fun foreground(command: Command.Foreground) {
        if (command.isForeground) {
            parts.scheduler.startPeriodic()
            if (isOptedIn && command.at - lastConfigAt >= CONFIG_REFRESH_MILLIS) refreshConfig(command.at)
        } else {
            parts.scheduler.stopPeriodic()
            parts.scheduler.requestFlush()
        }
    }

    /** Starts a new anonymous identity, device id and session; consent is kept. */
    private fun reset(now: Long) {
        identity = Identity(parts.uuid.next(now), parts.uuid.next(now), null)
        superProperties = emptyMap()
        session = null
        screen = ScreenState.NONE
        ReplayBridge.publishIdentityCleared()
        state.write(
            state.identityEntries(identity) +
                state.superPropertiesEntry(superProperties) +
                state.sessionEntries(null, screen),
        )
    }

    private fun optIn() {
        parts.optOutMarker.set(false)
        if (isOptedIn) return
        isOptedIn = true
        state.write(state.optInEntry(true))
        refreshConfig(parts.clock())
        parts.scheduler.requestFlush()
    }

    private fun optOut() {
        // Written first, so consent survives a database write that fails.
        parts.optOutMarker.set(true)
        isOptedIn = false
        state.write(state.optInEntry(false))
        ReplayBridge.publishIdentityCleared()
        parts.events.clear()
        sinceFlush = 0
        parts.scheduler.execute {
            parts.scheduler.cancelRetry()
            parts.uploader.reset()
        }
    }

    /** Rotates the session when needed; returns false when events must not be recorded. */
    private fun beginEvent(at: Long): Boolean {
        if (!isOptedIn || isRemoteDisabled) return false
        val next = sessionPolicy.advance(session, at)
        if (next.id != session?.id) screen = screen.forNewSession()
        session = next
        return true
    }

    @Suppress("LongParameterList") // Optional parts of the event schema.
    private fun emit(
        type: EventType,
        name: String,
        at: Long,
        properties: Map<String, String>,
        alias: AliasIds? = null,
        writeExtra: ((JsonWriter) -> Unit)? = null,
    ) {
        val current = checkNotNull(session) { "beginEvent must run before emit" }
        val event =
            EventData(
                eventId = parts.uuid.next(at),
                type = type,
                name = name,
                timestamp = Iso8601.format(at),
                identity = identity,
                userId = alias?.userId ?: identity.userId,
                previousId = alias?.previousId,
                sessionId = current.id,
                properties = properties,
                screen = screen,
                writeExtra = writeExtra,
            )
        val json = serializer.serialize(event, parts.dynamicContext())
        val dropped =
            parts.database.transaction {
                val trimmed = parts.events.append(at, json)
                state.write(state.sessionEntries(current, screen))
                trimmed
            }
        if (dropped > 0) PathLog.debug("Queue cap dropped $dropped old events")
        if (ReplayBridge.hasListener) publishToReplay(event, at)
        if (++sinceFlush >= parts.flushAtEvents) {
            sinceFlush = 0
            parts.scheduler.requestFlush()
        }
    }

    private fun publishToReplay(
        event: EventData,
        at: Long,
    ) {
        ReplayBridge.publishEvent(
            ReplayBridge.RecordedEvent(
                at = at,
                eventId = event.eventId,
                name = event.name,
                type = event.type.wire,
                sessionId = event.sessionId,
                anonymousId = event.identity.anonymousId,
                userId = event.userId,
                screenName = event.screen.name,
                screenSeq = event.screen.seq,
            ),
        )
    }

    private fun refreshConfig(now: Long) {
        lastConfigAt = now
        parts.scheduler.execute {
            val config = parts.config.fetch() ?: return@execute
            parts.uploader.resume()
            isRemoteDisabled = config.disables(parts.device.appVersion)
            if (isRemoteDisabled) PathLog.debug("Remote config disabled capture for this app version")
            parts.scheduler.requestFlush()
        }
    }

    private fun loadIdentity(now: Long) {
        val stored = state.identity()
        val anonymousId = stored.anonymousId ?: parts.uuid.next(now)
        val deviceId = stored.deviceId ?: parts.uuid.next(now)
        identity = Identity(anonymousId, deviceId, stored.userId)
        if (stored.anonymousId == null || stored.deviceId == null) {
            state.write(state.identityEntries(identity))
        }
    }

    private fun debugDrop(reason: String) {
        PathLog.debug("Ignored call: $reason")
    }

    private class AliasIds(
        val userId: String,
        val previousId: String,
    )

    private companion object {
        const val IDENTIFY_EVENT = "\$identify"
        const val ALIAS_EVENT = "\$alias"
        const val CONFIG_REFRESH_MILLIS = 60 * 60 * 1000L
    }
}
