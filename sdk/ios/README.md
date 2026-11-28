# Path iOS SDK

Path is a Swift package for iOS 15 and later. It uses Swift 6 language mode, which enables complete concurrency checking. The package has no third-party dependencies.

| Product | Planned responsibility |
| --- | --- |
| `PathCore` | Event queue, delivery, sessions, and identity |
| `PathAutocapture` | Screen and interaction capture |
| `PathReplay` | Session replay |

`PathAutocapture` and `PathReplay` depend on `PathCore`. All three targets build with their corresponding test targets. `PathCore` exposes the public API below; the other two products have no public API yet.

## Usage

```swift
import PathCore

Path.setup(writeKey: "<write key>", endpoint: URL(string: "https://path.example.com")!)
Path.optIn()  // users are opted out until this is called
Path.screen("Home")
Path.track("Order Created", properties: ["shipment_type": "regular"])
Path.identify("user-123", traits: ["plan": "pro"])
```

The API also has `alias(_:)`, `reset()`, `register(_:)`, `unregister(_:)`, `optOut()`, and `flush()`. Set `PathOptions(debugLogging: true)` to log SDK activity to the unified log under the `com.risyadul.path` subsystem; logs never include property values, user IDs, or keys. In a file that also imports SwiftUI, write `PathCore.Path`, because SwiftUI has its own `Path` type.

## How PathCore works

- **Callers never wait.** Each call records the time and a copy of its arguments, then hands them to one serial background queue. Up to 1,000 `track` and `screen` calls and 1,000 other calls can wait; beyond that a call is dropped and counted instead of blocking or growing memory. Setup, consent, `reset()`, and background calls are never dropped. Setup reads only the screen size on the main thread.
- **Events** follow `spec/schema/v1/event.json`: UUIDv7 event, session, anonymous, and batch IDs; millisecond timestamps with the local UTC offset; strings and property names truncated to 255 code points; at most 254 properties. Sessions rotate after 30 minutes without activity or 24 hours after they start. `device.id` is a random UUID per install, replaced by `reset()`. `identify(_:)` with a different user ID than the current one first acts like `reset()` (keeping consent), so one user's anonymous history is never linked to the next.
- **Queue.** SQLite through the system library, in Application Support (excluded from backup) with the `completeUntilFirstUserAuthentication` file protection class on iOS. A database that SQLite reports as corrupt or not a database is deleted and recreated. Any other open error keeps the files and defers setup to the next foreground or protected-data notification; calls made meanwhile wait in memory (up to 1,000) and replay in order. It keeps at most 10,000 events, 10 MB, and 7 days, dropping the oldest first. An event leaves the queue only when the collector returns `accepted` or `drop` for it. `optOut()` deletes the queue; SQLite zeroes deleted rows (`secure_delete`) and the opt-out truncates the write-ahead log (capped at 1 MB), so no event bytes stay on disk.
- **Delivery.** Gzipped `POST /v1/batch` with at most 50 events and 2.4 MB of uncompressed events. The SDK flushes every 15 seconds while the app is active, at 50 queued events, on entering the background (inside a background task), and when the network returns. A batch keeps its `batch_id` across retries after a network error, 408, 429, or 5xx, with full-jitter backoff from 1 to 30 seconds and `Retry-After` as a floor of up to one hour. Rows that get a per-event `retry` are resent under the same `batch_id`, which the collector uses to deduplicate its inserts; `accepted` and `drop` rows leave the queue. HTTP 413 halves the batch and only then assigns new batch IDs. HTTP 401, 403, 404, and 407 mean a write key, endpoint, or proxy problem: uploads stop for the rest of the process and the queue is kept. Other 4xx responses (400, 411, 415, 422…) reject the payload and drop the batch.
- **Remote config.** `GET /v1/config` at setup, on opt-in, and at most hourly on foreground, never while opted out. Responses and ETags are cached per project, app version, SDK name, and SDK version. `kill_switch` and `blocked_app_versions` stop capture and delivery.
- **Safety.** An internal error disables the SDK for the rest of the process (`PathKillSwitch`, readable by the other modules on the main actor) and never crashes the host app. Queued events stay on disk, unless SQLite reported the database as corrupt: then its files are deleted so the next launch starts clean. `optOut()` still works after that, and before setup or while storage is unavailable: it also writes an `opted-out` marker file next to the database, which setup honours even if the database still says opted in.

`PathCore` uses no Required Reason API besides `mach_absolute_time`. It does not use `UserDefaults` or file timestamps.

## Tests

`PathCoreTests` read the shared contract in `spec/`. A small test-only JSON Schema validator supports exactly the keywords those schemas use. It is checked against every fixture before it validates the batches and events the SDK produces against `spec/schema/v1/conformance/`. Delivery tests stub the network with `URLProtocol`.

## Main-thread budget

`PathCore` contains a main-actor-isolated timer with `package` access (usable by every Path target, invisible to host apps) for synchronous work. It measures elapsed time with `mach_absolute_time`, including any time the block spends waiting. The SDK keeps one shared instance: each call passes its own limit to `measure(maxCallNanoseconds:_:)` (for example 0.5 ms for a tap, 4 ms for a replay capture), while all calls draw from one rolling limit expressed as a percentage of the trailing second. Usage at the limit is within budget. Nested intervals count once toward rolling usage, work that throws still counts, and the timer charges its own bookkeeping to the rolling budget. Tests inject a monotonic clock and advance it without sleeping.

`mach_absolute_time` is a Required Reason API, so `PathCore` ships `PrivacyInfo.xcprivacy` declaring `NSPrivacyAccessedAPICategorySystemBootTime` with reason `35F9.1`. The manifest also declares the collected data types: device ID, user ID, product interaction, and coarse location (the collector derives it from the IP address), each linked to the user, not used for tracking, for analytics.

## Checks

Use macOS with a full Xcode installation selected and the iOS Simulator SDK available. The checks were verified with Swift 6.3 and Xcode 26.6. Run this from the repository root.

```sh
./sdk/ios/scripts/check.sh
```

The script runs `swift format lint`, `swift build`, `swift test` on macOS, and builds the `Path-Package` scheme for the generic iOS Simulator destination. The GitHub Actions workflow runs the same script on pushes to `main` and on pull requests that touch the package or its workflow.
