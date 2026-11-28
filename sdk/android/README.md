# Path Android SDK

| Module | Scope |
| --- | --- |
| `path-core` | Public `Path` API, event queue, uploader, remote config, kill switch and the main-thread budget meter |
| `path-autocapture` | View and lifecycle autocapture library |
| `path-replay` | Session replay library |
| `path-compose` | Optional Compose integration library with Compose on the compile classpath only |
| `sample` | View-based app that depends on all four SDK modules and sends events to a local collector |
| `benchmark` | Cold-start and scroll frame-timing Macrobenchmarks for the sample |

Only `path-core` has a public API so far (`path-core/api/path-core.api`). Android SDK 23 is the
application and library minimum, and the project compiles and targets API 36. The libraries emit
JVM 17 bytecode. Consumers need an Android build toolchain that supports JVM 17 class files.

## Usage

```kotlin
class App : Application() {
    override fun onCreate() {
        super.onCreate()
        Path.init(this, PathConfig(writeKey = "wk_…", endpoint = "https://path.example.com"))
    }
}

Path.optIn()                                   // users start opted out; the choice is persisted
Path.identify("user-42", mapOf("plan" to "pro"))
Path.register(mapOf("app_flavor" to "consumer")) // super properties on every track/screen event
Path.screen("Checkout")
Path.track("Order Created", mapOf("amount" to 120_000, "paid" to true))
Path.flush()
```

Java callers use the same static methods (`Path.track("Order Created", props)`).

- **Threading.** Every call is safe on the main thread. It records the call time, copies the
  arguments and hands them to the `path-core` worker thread through a lock-free queue: no disk,
  network or lock waits on the caller. `init` only starts that thread; the database, device info,
  lifecycle and network callbacks are set up on it. The in-memory hand-off queue holds at most
  5,000 calls and drops new calls beyond that.
- **Consent.** Nothing is recorded or sent before `optIn()`. `optOut()` deletes queued events.
- **Events** follow `spec/schema/v1/event.json`: UUIDv7 `event_id`, ISO-8601 timestamps with the
  local offset, a persisted UUIDv7 `anonymous_id`, a per-install random `context.device.id`
  (never an advertising or hardware id), and a UUIDv7 `session_id` that rotates after 30 minutes
  without events or 24 hours after it started. `screen.seq` counts screens within a session.
  Property values are sent as strings (strings, numbers, booleans, chars and enums; other values
  are skipped). Names and strings are cut to 255 code points and at most 254 properties are kept.
  `identify` and `alias` send `$identify` / `$alias`; `alias(userId, previousId)` defaults
  `previousId` to the current user id or the anonymous id. `reset()` rotates the anonymous id,
  device id and session and clears the user id and super properties.
- **Queue.** SQLite in `noBackupFilesDir` (app data, excluded from backups, never the cache
  directory), capped at 10,000 events, 10 MB and 7 days; the oldest rows go first. Rows are
  deleted only after a per-event `accepted` or `drop` result.
- **Upload.** `POST {endpoint}/v1/batch`, gzip, `Authorization: Bearer <writeKey>`, at most 50
  events and 2 MB per batch. Flushes after 50 new events, every 15 s while the app is in the
  foreground, when the app goes to the background and when the network returns. 408, 429, 5xx,
  unreadable responses and network errors keep the rows and back off with full jitter from 1 s to
  30 s, honouring `Retry-After` (capped at 30 minutes); a retry of the same rows reuses its
  `batch_id`. 413 halves the batch size (a single event that is still too large is dropped);
  other 4xx responses drop the batch and count it.
- **Remote config.** `GET {endpoint}/v1/config` at start, after `optIn()` and hourly on
  foreground, cached with its ETag per project, endpoint, app version and SDK version.
  `kill_switch` or a matching `blocked_app_versions` entry stops capture and uploads.
- **Safety.** Any internal throwable trips a process-wide kill switch; the SDK then stays inert
  and never throws into the app. With `debugLogging` (or `Path.setDebugLogging(true)`) the SDK logs
  to Logcat under the `Path` tag; logs never include properties, traits, ids or keys.
- **Dependencies.** `androidx.lifecycle:lifecycle-process` only. Networking uses
  `HttpURLConnection` and JSON is hand-written; no OkHttp, WorkManager or kotlinx-serialization.
  No consumer keep rules are needed (no reflection).

## Build and test

Install JDK 17 locally for the Gradle daemon and the build toolchain. The wrapper can launch
with JDK 17 or a newer JDK, including JDK 25 (which prints a harmless native-access warning), and selects the installed JDK 17 for the daemon.
Install Android SDK Platform 36 and Build Tools 35.0.0. Set `ANDROID_HOME` to the SDK path or
set `sdk.dir` in an ignored `local.properties` file. Run from `sdk/android`.

```sh
./gradlew build
./gradlew :path-core:testDebugUnitTest
./gradlew lint ktlintCheck detekt apiCheck checkComposeLeak
```

To try `path-core` in another app on this machine, publish it to the local Maven repository
(`~/.m2`, no remote repository is configured) and depend on `com.risyadul.path:path-core:0.1.0-SNAPSHOT`
from `mavenLocal()`:

```sh
./gradlew :path-core:publishToMavenLocal
```

`path-core` emits Kotlin 2.1 metadata and depends on the Kotlin 2.1 stdlib, so apps that build with
Kotlin 2.0 or newer can use it.

`path-core` unit tests run on the JVM with Robolectric (Android SDK 34). The conformance tests
validate the events and batches the SDK produces against `spec/schema/v1/conformance/*.json`,
read from `../../spec`, with a test-only JSON Schema validator. Upload tests run the real
`HttpURLConnection` transport against MockWebServer.

## Sample app

The sample initializes Path in `SampleApplication` and has buttons for opt in, track, screen,
flush and opt out. It reads the collector from Gradle properties, defaulting to the emulator's
host loopback and a fake key:

```sh
./gradlew :sample:installDebug -Ppath.endpoint=http://192.168.1.10:18080 -Ppath.writeKey=wk_dev
```

Debug builds allow cleartext HTTP (network security config in `src/debug`); release builds do not.

The build includes Android Lint, ktlint, detekt, public API comparison, and the Compose runtime dependency
check. Run `./gradlew apiDump` and review the changed API files after an intentional public API change.

## Performance

All main-thread capture paths use the SDK's shared `MainThreadBudget`. Each measurement supplies
its own per-call limit and draws from the same rolling allowance of 2% of the trailing second.
The shared meter is main-thread only: off-main calls run unmeasured, and only the SDK's own debug variant fails fast (published artifacts never throw). It prorates usage in the oldest bucket, which can overestimate
early work or underestimate late work by up to 3.90625 ms (3,906,250 ns) in either direction.

See [Path's SDK performance rules](../../docs/PLAN.md#performance-path-must-never-make-the-users-device-slow-release-blocker)
in the local project plan. Run the Macrobenchmarks on a physical Android device with API 29 or later.

```sh
./gradlew :benchmark:connectedCheck
```

The benchmark uses the signed, minified, profileable sample variant. Its startup and frame timings
establish a sample baseline for future SDK changes.
