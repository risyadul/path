# Path iOS SDK

Path is a Swift package for iOS 15 and later. It uses Swift 6 language mode, which enables complete concurrency checking. The package has no third-party dependencies.

| Product | Planned responsibility |
| --- | --- |
| `PathCore` | Event queue, delivery, sessions, and identity |
| `PathAutocapture` | Taps, screens, and failed HTTP requests |
| `PathReplay` | Session replay |

`PathAutocapture` depends on `PathCore`; `PathReplay` depends on both, reusing autocapture's touch hook and view markers as the Android SDK does. All three targets build with their corresponding test targets.

## Usage

```swift
import PathCore

Path.setup(writeKey: "<write key>", endpoint: URL(string: "https://path.example.com")!)
Path.optIn()  // users are opted out until this is called
Path.screen("Home")
Path.track("Order Created", properties: ["shipment_type": "regular"])
Path.identify("user-123", traits: ["plan": "pro"])
```

`alias(_:previousId:)` records an `$alias` event linking `previousId` (by default the current user ID, or the anonymous ID before `identify`) to a new user ID without adopting it; call `identify` to switch users. The API also has `reset()`, `register(_:)`, `unregister(_:)`, `optOut()`, and `flush()`. Set `PathOptions(debugLogging: true)` to log SDK activity to the unified log under the `com.risyadul.path` subsystem; logs never include property values, user IDs, or keys. In a file that also imports SwiftUI, write `PathCore.Path`, because SwiftUI has its own `Path` type.

## How PathCore works

- **Callers never wait.** Each call records the time and a copy of its arguments, then hands them to one serial background queue. Up to 1,000 `track` and `screen` calls and 1,000 other calls can wait; beyond that a call is dropped and counted instead of blocking or growing memory. Setup, consent, `reset()`, and background calls are never dropped. Setup reads only the screen size on the main thread.
- **Events** follow `spec/schema/v1/event.json`: UUIDv7 event, session, anonymous, and batch IDs; millisecond timestamps with the local UTC offset; strings and property names truncated to 255 code points; at most 254 properties, where an event's own properties always win over super properties. Sessions rotate after 30 minutes without activity or 24 hours after they start. `device.id` is a random UUID per install, replaced by `reset()`. `identify(_:)` with a different user ID than the current one first acts like `reset()` (keeping consent), so one user's anonymous history is never linked to the next.
- **Queue.** SQLite through the system library, in Application Support (excluded from backup) with the `completeUntilFirstUserAuthentication` file protection class on iOS. A database that SQLite reports as corrupt or not a database is deleted and recreated. Any other open error keeps the files and defers setup to the next foreground or protected-data notification; calls made meanwhile wait in memory (up to 1,000) and replay in order. It keeps at most 10,000 events, 10 MB, and 7 days, dropping the oldest first. An event leaves the queue only when the collector returns `accepted` or `drop` for it. `optOut()` deletes the queue; SQLite zeroes deleted rows (`secure_delete`) and the opt-out truncates the write-ahead log (capped at 1 MB), so no event bytes stay on disk.
- **Delivery.** Gzipped `POST /v1/batch` with at most 50 events and 2.4 MB of uncompressed events. The SDK flushes every 15 seconds while the app is active, at 50 queued events, on entering the background (inside a background task), and when the network returns. A batch keeps its `batch_id` across retries after a network error, 408, 429, or 5xx, with full-jitter backoff from 1 to 30 seconds and `Retry-After` as a floor of up to one hour. Rows that get a per-event `retry` are resent under the same `batch_id`, as the spec requires; storage is at-least-once and readers deduplicate by `event_id`. `accepted` and `drop` rows leave the queue. HTTP 413 halves the batch and only then assigns new batch IDs. HTTP 401, 403, 404, and 407 mean a write key, endpoint, or proxy problem: uploads stop for the rest of the process and the queue is kept. Other 4xx responses (400, 411, 415, 422…) reject the payload and drop the batch.
- **Remote config.** `GET /v1/config` at setup, on opt-in, and at most hourly on foreground, never while opted out. Responses and ETags are cached per project, app version, SDK name, and SDK version. `kill_switch` and `blocked_app_versions` stop capture and delivery.
- **Safety.** An internal error disables the SDK for the rest of the process (`PathKillSwitch`, readable by the other modules on the main actor) and never crashes the host app. Queued events stay on disk, unless SQLite reported the database as corrupt: then its files are deleted so the next launch starts clean. `optOut()` still works after that, and before setup or while storage is unavailable: it also writes an `opted-out` marker file next to the database, which setup honours even if the database still says opted in.

`PathCore` uses no Required Reason API besides `mach_absolute_time`. It does not use `UserDefaults` or file timestamps.

## Tests

`PathCoreTests` and `PathAutocaptureTests` read the shared contract in `spec/`. A small test-only JSON Schema validator in the `PathTestSupport` target (not part of any product) supports exactly the keywords those schemas use. It is checked against every fixture before it validates the batches and events the SDK produces against `spec/schema/v1/conformance/`. Delivery tests stub the network with `URLProtocol`.

The UIKit capture code compiles only for iOS. `swift test` runs the platform-independent autocapture and replay tests on macOS; `scripts/test-ios-simulator.sh` builds the package for the simulator and runs `PathAutocaptureTests` and `PathReplayTests` there with `simctl spawn … xctest`, because Swift packages have no host app for `xcodebuild test`. Without a host app there is no `UIApplication`: replay's capture tests draw with `CALayer.render(in:)` instead of `drawHierarchy`, and the full-capture timing test is skipped. `scripts/test-ios-hosted.sh` then runs `PathReplayTests` again inside a minimal UIKit app (`scripts/ios-test-host`, compiled with `swiftc` because Swift packages cannot declare app targets) that loads the test bundle and calls Swift Testing's entry point, so those tests capture with the real `drawHierarchy`. Because `drawHierarchy` costs about 10–28 ms on the simulator, tests that need a frame from it allow a larger per-capture budget there, and the 4 ms timing check is reported as a known issue on the simulator; it is enforced on a device. Set `PATH_IOS_SIMULATOR` to a device UDID to choose the simulator.

## Autocapture

```swift
import PathAutocapture
import PathCore

Path.setup(writeKey: "<write key>", endpoint: URL(string: "https://path.example.com")!)
PathAutocapture.install()  // main thread, once; later calls do nothing
```

Captured events follow the same consent, queue, and kill switch as every other event, and carry the current screen context and super properties.

- **Taps and long presses.** `install` hooks `UIApplication.sendEvent(_:)`, always calling UIKit's implementation first. A single-finger touch that ends within 10 pt of where it began is a tap when it lasted under 0.5 s and a long press when it lasted 0.5 s or more; scrolls (cancelled touches), drags, and multi-touch are ignored. The touch is attributed to the nearest interactive view from the touched view upward: an enabled `UIControl`, a table or collection view cell, a view with an enabled `UITapGestureRecognizer`, or an accessibility element with the button trait; for long presses also a view with an enabled `UILongPressGestureRecognizer` or a `UIContextMenuInteraction`. It becomes a `$tap` or `$long_press` event (`type: autocapture`, `interaction: tap` or `long_press`), the same names as the Android SDK, with an `element`:
  - `selector`: `[root]>Class:eq(i)#accessibilityIdentifier>…` from the window down to the target, where `i` is the index among siblings. Over 255 characters, the outermost segments are dropped and the selector starts with `…`.
  - `nodes`: the target, then its ancestors, at most 30: class name, `res_id` (accessibility identifier), `a11y_label` (≤ 64), and `text` (≤ 64) for the first four nodes only, from `UILabel` text or `UIButton` titles.
  - `path_id`: the nearest `view.pathId` from the target upward. `x_dp`/`y_dp` are relative to the target and `bounds` is its frame in window coordinates, all in points.
- **Privacy.** Text is never read from text inputs (any `UITextInput`, including secure fields) or from a view with `view.pathMasked = true` or anything inside it; their accessibility labels are dropped too. On a secure screen (the window, or the view of the visible view controller, is `pathMasked`) no node of a tap carries text or an accessibility label, wherever the tap lands. Cells never report an accessibility label because UIKit builds it from their subviews. Path only walks up the `superview` chain and never into subviews.
- **Frustration signals** are sent on every tap and long press as `"true"`/`"false"` strings, because event properties are strings: `$rage_tap` is `"true"` on the third and later taps within 1 s and 30 pt of each other (long presses are never rage taps), and `$dead_tap` is `"true"` when no interactive view received the touch (never inside SwiftUI hosting views, which handle taps internally).
- **Screens.** `install` hooks `UIViewController.viewDidAppear(_:)` (UIKit first) and records `screen` events. It skips navigation, tab bar, page, and split view controllers, controllers defined by the OS (alerts, system pickers, `UIHostingController`), children embedded in other containers, and a controller that reappears with no other screen in between. The name is the class name without module or generic arguments, unless the controller adopts `PathScreenNameProviding` (`pathScreenName`; nil hides it, a name overrides every skip rule).
- **SwiftUI.** `.pathScreen("Home")` records a screen on appear. `.pathId("pay")` sets the accessibility identifier and `.pathMask(id:)` adds the `path-mask` marker to it; Path sees them where SwiftUI backs the view with a UIKit view. `.pathMask(id:)` also places a transparent `pathMasked` view behind the content, so session replay paints over it.
- **Failed requests.** Opt in per session or task; Path never swizzles `URLSession` or registers a `URLProtocol`:

  ```swift
  let session = URLSession(configuration: .default,
                           delegate: PathURLSessionMetrics(forwardingTo: myDelegate),
                           delegateQueue: nil)
  let (data, _) = try await URLSession.shared.data(for: request,
                                                   delegate: PathURLSessionMetrics.shared)
  ```

  Responses with status 400–599 become `$network_error` events (`type: network_error`) with the method, the path without query or fragment (segments that look like IDs, UUIDs, emails, or tokens become `:id`), the status, the duration from the task metrics, and a `$host` property. Transport errors have no status and are not recorded. Every delegate callback is forwarded to the wrapped delegate.
- **Cost.** Taps and screens are measured with the shared main-thread budget (0.5 ms per call, 5% of the trailing second for the whole SDK). The main thread only walks the `superview` chain into an immutable snapshot; selector building, truncation, and JSON encoding run on the SDK queue. Taps are never skipped for the rolling budget: they are rare and cannot be captured again, so they count toward it and replay waits instead. A 35-level chain measured a p95 of about 0.08 ms per tap in a Debug build on the iOS Simulator (Apple M4 Pro). Any internal error trips the process-wide kill switch.

## Session replay

```swift
import PathReplay

PathReplay.install()  // main thread, once, after Path.setup
Path.optInReplay()    // separate consent; Path.optIn() is needed as well
```

Replay records masked screenshots of the key window, the touch trail, and screen and event markers into `spec/replay/v1/replay.proto` chunks.

- **When it records.** Only while `Path.setup` ran, the user opted in to analytics and to replay (`Path.optInReplay()`/`optOutReplay()`, also `PathReplay.optIn()`/`optOut()`; stored on the device, off by default), `/v1/config` enables replay, the session is sampled, and the device is on Wi-Fi or Ethernet (cellular only when `cellular_allowed`). Sampling is sticky per session and identical on every SDK: the first 8 bytes of SHA-256(lowercase session ID), big-endian, divided by 2^64, below `sample_rate`. Opting out of either consent deletes every unsent chunk.
- **Capture.** `layoutSubviews` only sets a dirty flag; touches, keyboard changes, and screen events mark the screen dirty too. A run-loop observer and a default-mode timer capture after a change, at most `max_fps` per second (5 by default), never while scrolling, and only when the main thread was idle and the last run-loop iteration was not slow. A main thread that stays busy is never captured; the check backs off (up to 1 s) and waits. `drawHierarchy(in:afterScreenUpdates: false)` draws into a pooled bitmap at most 360 px wide (1 px per point or less).
- **Masking.** One pass over the view tree collects rectangles to paint over: labels with text, text fields and text views, image views with non-symbol images, `CATextLayer` text (a view's own layer or a plain sublayer), app views whose class overrides `draw(_:)` (OS framework classes excluded; cached per class), `WKWebView`, video (`AVPlayerLayer`, `AVSampleBufferDisplayLayer`), and each SwiftUI hosting view as a whole. Secure entry (`isSecureTextEntry`, password and one-time-code content types, SwiftUI secure fields) is always masked. `view.pathMasked` (or the `path-mask` identifier, or SwiftUI `.pathMask()`) masks a subtree; `view.pathUnmasked` (or `path-unmask`) shows one; a mask wins on the same view. An unmasked container never reveals text inputs, web views, video, or SwiftUI hosting views inside it: those are shown only by an unmask on that view itself. For SwiftUI that means `pathUnmasked` on the hosting view or `.pathReplayUnmask()` on the root view of the hosting controller; SwiftUI content is not masked layer by layer until a test with a host app proves it, so `.pathReplayUnmask()` below the root has no effect. Remote masking rules from `/v1/config` apply by class, `path_id`, or selector. A mask rule this SDK cannot apply masks the whole window and is counted as `path.config.masking_rule_fallback`; an unmask rule it cannot fully parse is dropped. A masked view's subviews are not visited, so a masked container paints its whole bounds. Masks are painted as solid blocks covering each whole view on the replay queue, before the frame is hashed or encoded, so unmasked pixels of a masked view never reach JPEG data.
- **Secure screens.** When the window, or the view of the visible view controller (following presentations, navigation and tab bar controllers), is `pathMasked`, nothing is drawn: replay records one empty frame with `IMAGE_FORMAT_UNSPECIFIED`, which players show as a hidden screen. No touches are recorded while the screen is secure, and a finger that comes down on a masked view (`pathMasked`, the `path-mask` identifier, or secure text entry) is left out of the touch trail until it lifts.
- **Chunks and queue.** Records are chunked at 64 KiB (1 MiB hard cap) or 30 s, gzipped, and stored as files in Application Support (excluded from backup, `completeUntilFirstUserAuthentication` on iOS), at most 20 MB and 7 days, oldest dropped first. Chunk indexes increase per session and survive relaunches.
- **Upload.** `POST {endpoint}/v1/replay`, oldest first, with PathCore's response rules: 2xx deletes; 401, 403, 404, and 407 pause uploads for the process and keep the files; 408, 429, 5xx, and network failures keep the file and back off with jitter, honouring `Retry-After`; any other 4xx (including 413) drops the chunk. Resending a chunk replaces it on the server. The engine state (consent included) is read again right before each chunk is sent, and an opt-out cancels the request in flight. A replay disk error stops replay for the current session only; it never trips the process-wide kill switch, and analytics is unaffected.
- **Cost.** Each capture is measured with the shared main-thread budget: at most 4 ms per capture and 5% of the trailing second for the whole SDK. When the rolling budget is used up, the capture waits. The `drawHierarchy` cost is measured and smoothed, and kept in `capture-state.json` in the replay folder for the next launch of the same build (`CFBundleVersion`). The hierarchy pass stops early so the estimated draw still fits, and the draw is skipped, never started, when it would not. One capture over 4 ms, or a draw estimate that leaves less than 1 ms for the hierarchy pass, is thrown away without encoding and turns replay off for the process and, through the same file, for that build for seven days; a new build measures again. Five aborted passes in a row stop replay for the session. JPEG encoding, hashing, chunking, storage, and upload run on a utility queue. On the iOS Simulator (Debug, Apple M4 Pro), the hierarchy pass over 961 views measured p95 0.7–0.8 ms (budget 1 ms). `drawHierarchy` itself cannot run in the hostless test runner; in a throwaway host app it cost about 19 ms even for an empty window and p95 28 ms for 961 views at one capture every 250 ms, so on the simulator the first capture exceeds the 4 ms budget and replay stays off for that build. Device numbers are still to be measured.
- **Privacy manifest.** `PathReplay` ships its own `PrivacyInfo.xcprivacy` declaring product interaction and other usage data (screen recordings), linked to the user, not used for tracking, for analytics.

## Main-thread budget

`PathCore` contains a main-actor-isolated timer with `package` access (usable by every Path target, invisible to host apps) for synchronous work. It measures elapsed time with `mach_absolute_time`, including any time the block spends waiting. The SDK keeps one shared instance: each call passes its own limit to `measure(maxCallNanoseconds:_:)` (for example 0.5 ms for a tap, 4 ms for a replay capture), while all calls draw from one rolling limit expressed as a percentage of the trailing second. Usage at the limit is within budget. Nested intervals count once toward rolling usage, work that throws still counts, and the timer charges its own bookkeeping to the rolling budget. Tests inject a monotonic clock and advance it without sleeping.

`mach_absolute_time` is a Required Reason API, so `PathCore` ships `PrivacyInfo.xcprivacy` declaring `NSPrivacyAccessedAPICategorySystemBootTime` with reason `35F9.1`. The manifest also declares the collected data types: device ID, user ID, product interaction, and coarse location (the collector derives it from the IP address), each linked to the user, not used for tracking, for analytics.

## Checks

Use macOS with a full Xcode installation selected and the iOS Simulator SDK available. The checks were verified with Swift 6.3 and Xcode 26.6. Run this from the repository root.

```sh
./sdk/ios/scripts/check.sh
```

The script runs `swift format lint`, `swift build`, `swift test` on macOS, builds the `Path-Package` scheme for the generic iOS Simulator destination, runs the autocapture and replay tests on an available iPhone simulator, hostless and then (replay) inside the test host app. The GitHub Actions workflow runs the same script on pushes to `main` and on pull requests that touch the package or its workflow.
