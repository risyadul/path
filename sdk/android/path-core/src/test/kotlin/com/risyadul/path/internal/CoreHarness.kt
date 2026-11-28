package com.risyadul.path.internal

import com.risyadul.path.internal.config.ConfigFetcher
import com.risyadul.path.internal.event.DeviceInfo
import com.risyadul.path.internal.event.DynamicContext
import com.risyadul.path.internal.json.JsonReader
import com.risyadul.path.internal.net.Backoff
import com.risyadul.path.internal.net.BatchUploader
import com.risyadul.path.internal.net.HttpTransport
import com.risyadul.path.internal.net.InflightBatch
import com.risyadul.path.internal.net.UploadTarget
import com.risyadul.path.internal.store.EventStore
import com.risyadul.path.internal.store.OptOutMarker
import com.risyadul.path.internal.store.PathDatabase
import org.robolectric.RuntimeEnvironment
import java.util.Random

/** Runs scheduler work inline so tests can drive [Core] synchronously. */
internal class InlineScheduler : FlushScheduler {
    override var flushTask: () -> Long? = { null }
    var flushRequests = 0
    var retryCancels = 0
    var isPeriodic = false

    override fun requestFlush() {
        flushRequests++
    }

    override fun startPeriodic() {
        isPeriodic = true
    }

    override fun stopPeriodic() {
        isPeriodic = false
    }

    override fun cancelRetry() {
        retryCancels++
    }

    override fun execute(task: () -> Unit) {
        task()
    }
}

/** Builds a [Core] over a real database with fake time, transport and device context. */
internal class CoreHarness(
    val database: PathDatabase,
    val transport: HttpTransport,
    appVersion: String = "1.2.0",
    endpoint: String = "https://collector.example",
    marker: OptOutMarker = OptOutMarker.at(RuntimeEnvironment.getApplication()),
) {
    var now = T0
    val scheduler = InlineScheduler()
    val events = EventStore(database)
    private val uuid = Uuid7(Random(11))
    private val target = UploadTarget(endpoint, "wk_test", "path-android/test")
    val device = DeviceInfo("example.path.demo", appVersion, "42", "Demo Phone", "Example Devices", "16")
    var dynamic = DynamicContext(393.5, 852.0, 2.75, "wifi", "", "id-ID")
    val uploader = BatchUploader(events, InflightBatch(database), transport, target, uuid, Backoff(Random(5)), { now })
    val core: Core =
        Core(
            CoreParts(
                database = database,
                events = events,
                uploader = uploader,
                config = ConfigFetcher(database, transport, target, appVersion, "path-android", "0.1.0"),
                scheduler = scheduler,
                device = device,
                dynamicContext = { dynamic },
                isNetworkConnected = { true },
                uuid = uuid,
                clock = { now },
                sdkName = "path-android",
                sdkVersion = "0.1.0",
                flushAtEvents = 3,
                optOutMarker = marker,
            ),
        ).also(Core::start)

    fun send(command: Command) {
        core.handle(command)
    }

    fun track(
        name: String,
        properties: Map<String, Any?>? = null,
    ) = send(Command.Track(now, name, properties))

    fun screen(name: String) = send(Command.Screen(now, name, null))

    /** Stored events, oldest first, as raw JSON. */
    fun storedJson(): List<String> = events.oldest(Int.MAX_VALUE, Long.MAX_VALUE).map { it.json }

    fun stored(): List<Map<*, *>> = storedJson().map { JsonReader.parse(it) as Map<*, *> }

    companion object {
        const val T0 = 1_795_838_880_000L
    }
}
