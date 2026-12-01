# Path Android SDK

| Module | Scope |
| --- | --- |
| `path-core` | Public `Path` API, event queue, uploader, remote config, kill switch and the main-thread budget meter |
| `path-autocapture` | Tap, screen and OkHttp network-error autocapture for Views, Activities and Fragments |
| `path-replay` | Masked-screenshot session replay with touch trail, screen and event markers (API 28+) |
| `path-compose` | Compose tap capture, `Modifier.pathId`/`pathMask` and Navigation screens; Compose and Navigation are compile-only |
| `sample` | View-based app; its `withPath` flavor depends on all four SDK modules and sends events to a local collector, its `withoutPath` flavor has no SDK |
| `benchmark` | Cold-start and scroll frame-timing Macrobenchmarks for both sample flavors |
| `microbenchmark` | Jetpack Microbenchmarks of the main-thread cost of `Path.init`, `track` and `screen`, plus the 2 ms init budget test |

`path-core`, `path-autocapture`, `path-replay` and `path-compose` have public APIs (`*/api/*.api`). Android SDK 23 is the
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
Path.register(mapOf("app_flavor" to "consumer")) // super properties on track, screen and autocaptured events
Path.screen("Checkout")
Path.track("Order Created", mapOf("amount" to 120_000, "paid" to true))
Path.flush()
```

Java callers use the same static methods (`Path.track("Order Created", props)`). Every argument
may be null: a null name, id, context or config ignores the call, a null map means no properties,
and null or non-String map keys are skipped. A property map that another thread changes while it
is being copied drops that one call.

- **Threading.** Every call is safe on the main thread. It records the call time, copies the
  arguments and hands them to the `path-core` worker thread through a lock-free queue: no disk,
  network or lock waits on the caller. `init` registers the activity lifecycle callbacks and starts
  that thread; the database, device info and network callback are set up on it. The in-memory hand-off queue holds at most
  5,000 calls and drops new calls beyond that.
- **Consent.** Nothing is recorded or sent before `optIn()`. `optOut()` deletes queued events.
  It also writes an empty `path-core.opted-out` marker file next to the database (on the worker
  thread); start-up reads it before anything else and stays opted out even if the database still
  says opted in, and `optIn()` removes it. `optOut()` still works after the kill switch tripped:
  it then starts one short-lived background thread that writes the marker and, if the database
  opens, the opted-out state and an empty queue.
- **Events** follow `spec/schema/v1/event.json`: UUIDv7 `event_id`, ISO-8601 timestamps with the
  local offset, a persisted UUIDv7 `anonymous_id`, a per-install random `context.device.id`
  (never an advertising or hardware id), and a UUIDv7 `session_id` that rotates after more than
  30 minutes without events, more than 24 hours after it started, or when the clock moves more
  than 60 s before its start (smaller out-of-order steps stay in the session). `screen.seq` counts screens within a session.
  Property values are sent as strings (strings, numbers, booleans, chars and enums; other values
  are skipped). Names and strings are cut to 255 code points and at most 254 properties are kept;
  event properties win over super properties, which only fill the room left under that cap.
  `context.network.type` is `wifi`, `cellular`, `ethernet`, `other` (VPN, Bluetooth…), `none` or
  `unknown`, taken from the connectivity callback; the carrier name is read when a network
  becomes available.
  `identify` and `alias` send `$identify` / `$alias`; `alias(userId, previousId)` defaults
  `previousId` to the current user id or the anonymous id. `reset()` rotates the anonymous id,
  device id and session and clears the user id and super properties. `identify` with a different
  user id than the current one first acts like `reset()` (keeping consent), so one user's
  anonymous history is never linked to the next; the same user again without traits records
  nothing.
- **Queue.** SQLite in `noBackupFilesDir` (app data, excluded from backups, never the cache
  directory), capped at 10,000 events, 10 MB and 7 days; the oldest rows go first. Rows are
  deleted only after a per-event `accepted` or `drop` result.
- **Upload.** `POST {endpoint}/v1/batch` over keep-alive connections, gzip, `Authorization: Bearer <writeKey>`, at most 50
  events and 2 MB per batch. Flushes after 50 new events, every 15 s while the app is in the
  foreground, when the app goes to the background and when the network returns. 408, 429, 5xx,
  unreadable responses, network errors and per-event `retry` results keep the rows and back off
  with full jitter from 1 s to 30 s, honouring `Retry-After` (capped at 30 minutes). A batch keeps
  its `batch_id` until all of its rows are resolved: retries resend exactly its remaining rows,
  never newer ones, also after the process restarts. 413 halves the batch size under a new
  `batch_id` (a single event that is still too large is dropped) until the queue drains. 401, 403,
  404 and 407 mean a wrong write key or endpoint: uploads pause for the rest of the process, or
  until a config fetch succeeds, and the rows stay queued (the 7-day cap still applies). Other 4xx
  responses are payload errors that drop the batch and count it. `optOut()` also forgets the
  in-flight batch and cancels a pending retry.
- **Remote config.** `GET {endpoint}/v1/config` at start, after `optIn()` and hourly on
  foreground, cached with its ETag per project, endpoint, app version and SDK version.
  `kill_switch` or a matching `blocked_app_versions` entry stops capture and uploads.
- **Safety.** Any internal throwable trips a process-wide kill switch; the SDK then stays inert
  and never throws into the app. Tripping it unregisters the activity and network callbacks, stops
  the SDK threads and closes the database. A full disk is not an internal error: the call that
  could not be stored is dropped and the SDK keeps running. A database SQLite reports as corrupt
  or not a database is recreated when it opens; corruption found later trips the kill switch and
  deletes the database files (not the opt-out marker) when it closes, so the next launch starts
  clean. Any other open error (disk I/O, cannot open, full) keeps the files and leaves the SDK idle
  without tripping the kill switch: calls wait in memory (up to 1,000, then they are dropped and
  counted) and the open is retried when the app next comes to the foreground. With `debugLogging` (or `Path.setDebugLogging(true)`) the SDK logs
  to Logcat under the `Path` tag; logs never include properties, traits, ids or keys.
- **Dependencies.** None at runtime (`androidx.annotation` is compile-only). Foreground and
  background come from `Application.ActivityLifecycleCallbacks` with a started-activity counter
  that ignores configuration changes, registered in `init`. Networking uses
  `HttpURLConnection` and JSON is hand-written; no OkHttp, WorkManager or kotlinx-serialization.
  No consumer keep rules are needed (no reflection).

## Autocapture

```kotlin
Path.init(this, config)
PathAutocapture.install(this)                  // in Application.onCreate, after Path.init
PathCompose.install()                          // only if the app uses Compose
PathCompose.trackNavigation(navController)     // per NavController (Compose or Fragment navigation)
OkHttpClient.Builder().addInterceptor(PathOkHttpInterceptor()).build()

view.pathId("checkout.pay")                    // stable element id (Java: PathViews.pathId(view, id))
view.pathMask()                                // never read text inside this view
Modifier.pathId("checkout.pay").pathMask()     // Compose equivalents; testTag is the fallback id
@PathScreen("Checkout") class CheckoutFragment : Fragment()
```

Autocapture follows `Path`'s consent: nothing is captured before `optIn()`, and the kill switch
and remote config stop it. There is no Gradle plugin, no bytecode rewriting and no `setText` hook.

- **Taps.** Each window's `Window.Callback` is wrapped once: Activities through
  `ActivityLifecycleCallbacks`, DialogFragments through `FragmentLifecycleCallbacks`, and other
  dialogs on API 29+ through the public `WindowInspector` (their `Window` comes from one hidden
  `DecorView` field; after the first failed read, such dialogs are skipped for the process). The app's callback always runs
  first. A gesture is a tap when it stays within the touch slop with one pointer; held past the
  long-press timeout it is a long press (`$tap` / `$long_press` events, `type: autocapture`).
- **Element.** The hit test walks one branch from the root to the deepest visible view, then the
  tap is attributed to the nearest enabled clickable ancestor (or an `AdapterView` row with an item
  listener). Only that target and its ancestors are read: class, resource id, `contentDescription`
  (≤ 64 code points), the index in the parent and text of the first four nodes. Children are
  never visited. `EditText`, password fields, anything inside `pathMask()` and every node of a tap
  on a `FLAG_SECURE` window never have their text or labels read. `selector` is `[root]>Class:eq(i)#resEntry>…` (≤ 255 code points, cut from the
  root side), `nodes` lists the target first (≤ 30), `path_id` is the nearest `pathId()`, and
  position and bounds are in dp. In Compose roots the same model comes from the unmerged semantics
  tree: each node reports only its own text and content description, never its children's
  (`Compose:<Role>` nodes, `testTag` as the resource id).
- **Frustration.** `$rage_tap` is `"true"` when at least 3 taps land within 1 s and 30 dp;
  `$dead_tap` is `"true"` when no clickable view or semantics node was hit.
- **Screens.** Activity and androidx Fragment resumes propose a screen; only the last proposal in
  100 ms is recorded, so the innermost visible Fragment wins. DialogFragments, hidden Fragments,
  Fragments without a view (such as Play services' lifecycle fragment) and Fragments that host
  another shown Fragment (such as `NavHostFragment`, which reports its resume after the Fragment
  it shows) are not screens. Names come from `@PathScreen`, then `PathAutocaptureConfig.screenNamer`,
  then the class's simple name. Navigation destinations use the route pattern (never argument values),
  or a `PathRouteNamer`. The consumer rules keep `@PathScreen` and Fragment class names in minified
  apps; give other screens explicit names.
- **Network errors.** `PathOkHttpInterceptor` records `$network_error` for HTTP 400–599 with the
  method, status, time to response headers and the URL path without query or fragment; numeric,
  UUID, hex, email, long-digit and token segments become `:id` (or pass a `PathRouteTemplate`).
  The host is the `$host` property. Bodies, headers and query values are never read. Failures
  without a response are not recorded (the schema requires a status).
- **Main thread.** A tap costs one measured capture on the shared `MainThreadBudget`, aiming at
  0.5 ms (slower captures are counted). Taps are never skipped for the rolling 5% budget: they are
  rare and cannot be captured again, so they count toward it and replay backs off instead. Class and resource names, selectors, rage taps and JSON are built on the
  `path-core` worker. One input event produces at most one interaction.

## Session replay

```kotlin
PathAutocapture.install(this) // window tracking and the touch hook
PathReplay.install(this)      // in Application.onCreate, after Path.init

Path.optIn()
Path.optInReplay()            // separate replay consent (Java: PathReplay.optIn()); default off, persisted
view.pathUnmask()             // show safe content; pathMask() hides more
```

- **When it records.** Replay consent and analytics consent are both given, `/v1/config` has
  `replay.enabled`, the session is sampled (sticky: the first 8 bytes of
  SHA-256(lowercase(session_id)) as a fraction of 2^64 below `sample_rate`), the network is Wi-Fi
  or Ethernet (cellular and `other` only with `cellular_allowed`; offline or unknown never), the
  kill switch is off and the device runs API 28+. On API 23–27 `PathReplay.install` does nothing
  and `stats()` reports `unsupported_api`: before API 28 a window `PixelCopy` includes the surface
  insets of dialogs, so the pixels would not line up with the masks. After replay opt-out or a
  kill switch the draw, layout and scroll listeners are removed.
- **Capture.** Per root window an `OnDrawListener` only bumps a counter. At most `max_fps` times a
  second (default 5) the replay thread arms one `MessageQueue.IdleHandler`; on idle it skips when
  the last frame was slow (FrameMetrics, delivered off the main thread: past its own deadline on
  API 31+, so pipelined frames on 90/120 Hz displays still count as on time; over 1.5 refresh
  intervals before that) or the shared 5% budget is spent, walks the tree once for mask
  rectangles (≤ 8 ms, aborted and skipped past that) and calls `PixelCopy` into a pooled bitmap
  scaled to ≤ 360 px wide. A window with changes not drawn yet is not walked. From API 34 the main
  thread makes the request, which returns at once; on API 28–33 `PixelCopy` reads pixels back on
  the calling thread, so the request is posted to the replay thread, for the walked window size,
  and the main thread does not wait for it. There the readback still runs on the app's
  RenderThread and can delay the next frame. The request is made under a lock
  and only for a window that is attached, visible, and not closing: an Activity's pause closes its
  window and its dialogs, a decor's detach closes its window, and a hidden dialog (`hide()`) is
  invisible before its surface is released. The main thread waits on that lock only when a window
  closes during a readback, while the replay thread holds it at display priority. On API 28–33 a
  paused Activity's window (under a permission dialog, say) is not captured. Skips show in
  `skipped_closing_window` and `skipped_pending_draw`. When anything drew between the walk and
  the copy (a looping animation, say), the tree is walked again at the next idle and the frame is
  kept only if every mask rectangle is exactly where it was (`frames_rechecked`), else dropped
  (`frames_stale`). Masking, deduplication, WebP encoding (lossy on API 30+),
  chunking, storage and upload run on background threads. `FLAG_SECURE` windows are never copied;
  they leave a frame record with no image, record no touches, and their taps carry no text or
  labels.
- **Masking.** Text, inputs, images, WebView, SurfaceView, TextureView and Compose roots are painted
  over with one solid block per view. A view's own `pathUnmask()`/`pathMask()` (or the tags
  `"path:unmask"`/`"path:mask"`) or remote rule beats its parent's; mask beats unmask on the same
  view; inputs and opaque views (WebView, video surfaces, Compose roots) are unmasked only by a
  decision on that view itself, never an inherited one, and password fields never. App and
  third-party classes that override `onDraw`/`dispatchDraw` and views with bitmap backgrounds are
  masked unless unmasked; finding that out takes reflection, so it runs once per class on the
  replay thread and a class not checked yet is masked meanwhile. A group masked on itself is
  painted as one block unless a descendant is unmasked; content inside rotated or scaled views is
  masked by their transformed bounds. Remote `masking_rules` follow the fail-closed reader in
  `spec/README.md`; when every rule matches on class alone, a view's decision is cached per class.
  On a vivo V2236 (MT6765) a walk of the 160 visible views of a production home screen takes
  p50 3.1 ms and p90 4.0 ms once warm.
- **Wire and upload.** `ReplayChunk` protobuf (`spec/replay/v1/replay.proto`, hand-written
  encoder) gzipped to `POST /v1/replay`, closed at ~60 KiB, 30 s, app background or session change.
  Chunks wait in `noBackupFilesDir/path-replay/queue` (≤ 20 MB and ≤ 7 days, oldest dropped).
  Consent is checked again right before each upload. Responses follow path-core's rules:
  401/403/404/407 pause, other 4xx drop, 408/429/5xx retry with jitter. A disk error turns replay
  off for the session only; it never trips the SDK kill switch.
- **Self-protection.** Three captures over 8 ms, or three rolling-budget overruns after a capture,
  within one minute turn replay off for the process; older strikes are forgotten. A walk that
  fills per-class caches for the first time (class names, resource names) is not a strike: that
  cost does not recur. The verdict is
  stored per app build for 7 days, so later sessions and launches start with replay off. The app's
  own slow frames are not strikes: replay only skips capturing right after them.
- **Test builds on slow devices.** `PathReplayOptions(maxCaptureMillis = 16,
  mainThreadBudgetPercent = 10)` passed to `PathReplay.install` raises the per-capture walk deadline
  and its self-protection threshold (8–16 ms) and the SDK-wide rolling main-thread allowance that
  replay and autocapture share (5–10% of each second). Both are clamped. Use them only in internal
  builds, for example to try replay on an emulator or a low-end phone; performance numbers from
  such a build are not comparable.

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

Unit tests run on the JVM with Robolectric (Android SDK 34). The conformance tests
validate the events and batches the SDK produces against `spec/schema/v1/conformance/*.json`,
read from `../../spec`, with a test-only JSON Schema validator. Upload tests run the real
`HttpURLConnection` transport against MockWebServer. `AutocaptureEndToEndTest` sends taps, screens
and OkHttp errors through the real SDK to MockWebServer and validates them against the same schemas.

`path-autocapture` also has an instrumented per-tap timing test (p95 ≤ 0.5 ms on a 24-level,
~150-view tree):

```sh
./gradlew :path-autocapture:connectedDebugAndroidTest
```

## Sample app

The sample initializes Path, autocapture and replay in `SampleApplication` and has buttons (with
`pathId`s) for opt in, track, screen, flush, opt out and the replay demo, above a 60-row list whose
rows record a track event. The replay demo screen has replay consent buttons, images, a
RecyclerView, text and password inputs, a WebView and an unmasked label. It reads the collector from Gradle properties, defaulting to the emulator's
host loopback and a fake key:

```sh
./gradlew :sample:installWithPathDebug -Ppath.endpoint=http://192.168.1.10:18080 -Ppath.writeKey=wk_dev
```

The `withoutPath` flavor (`com.risyadul.path.sample.nopath`) is the same app with the SDK calls
compiled to no-ops and no SDK on its classpath; it is the baseline for the Macrobenchmarks.

Debug builds allow cleartext HTTP (network security config in `src/debug`); release builds do not.

The build includes Android Lint, ktlint, detekt, public API comparison, and the Compose runtime dependency
check. Run `./gradlew apiDump` and review the changed API files after an intentional public API change.

## Performance

All main-thread capture paths use the SDK's shared `MainThreadBudget`. Each measurement supplies
its own per-call limit and draws from the same rolling allowance of 5% of the trailing second (50 ms; Heap and
Contentsquare together added about 183 ms per second on a Xiaomi 12T).
The shared meter is main-thread only: off-main calls run unmeasured, and only the SDK's own debug variant fails fast (published artifacts never throw). It prorates usage in the oldest bucket, which can overestimate
early work or underestimate late work by up to 3.90625 ms (3,906,250 ns) in either direction.

See [Path's SDK performance rules](../../docs/PLAN.md#performance-path-must-never-make-the-users-device-slow-release-blocker)
in the local project plan. Run the Macrobenchmarks on a physical Android device with API 29 or later.

```sh
./gradlew :benchmark:connectedWithPathBenchmarkAndroidTest
./gradlew :benchmark:connectedWithoutPathBenchmarkAndroidTest
./gradlew :microbenchmark:connectedReleaseAndroidTest
```

The Macrobenchmarks use the signed, minified, profileable `benchmark` build of each sample flavor;
the difference between the `withPath` and `withoutPath` start-up and frame timings is Path's cost
(alternate the runs, ABBA, as the release gates require). The Microbenchmarks run on the main
thread against a non-debuggable build: `Path.init` cold (each iteration stops the previous
instance outside the timed region), and `track`/`screen` with the queue drained outside the timed
region. `PathInitBudgetTest` fails when the median cold `Path.init` takes more than 2 ms on the main
thread. Benchmark-only hooks live in the restricted `PathTestHooks` object.
`tapFrames` opts in, then taps buttons and list rows; compare the flavors for the per-tap
autocapture cost.
