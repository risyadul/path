# Path iOS SDK

Path is a Swift package for iOS 15 and later. It uses Swift 6 language mode, which enables complete concurrency checking. The package has no third-party dependencies.

| Product | Planned responsibility |
| --- | --- |
| `PathCore` | Event queue, delivery, sessions, and identity |
| `PathAutocapture` | Screen and interaction capture |
| `PathReplay` | Session replay |

`PathAutocapture` and `PathReplay` depend on `PathCore`. All three targets build with their corresponding test targets. The package currently exposes no public SDK API.

## Main-thread budget

`PathCore` contains a main-actor-isolated timer with `package` access (usable by every Path target, invisible to host apps) for synchronous work. It measures elapsed time with `mach_absolute_time`, including any time the block spends waiting. The SDK keeps one shared instance: each call passes its own limit to `measure(maxCallNanoseconds:_:)` (for example 0.5 ms for a tap, 4 ms for a replay capture), while all calls draw from one rolling limit expressed as a percentage of the trailing second. Usage at the limit is within budget. Nested intervals count once toward rolling usage, work that throws still counts, and the timer charges its own bookkeeping to the rolling budget. Tests inject a monotonic clock and advance it without sleeping.

`mach_absolute_time` is a Required Reason API, so `PathCore` ships `PrivacyInfo.xcprivacy` declaring `NSPrivacyAccessedAPICategorySystemBootTime` with reason `35F9.1`.

## Checks

Use macOS with a full Xcode installation selected and the iOS Simulator SDK available. The checks were verified with Swift 6.3 and Xcode 26.6. Run this from the repository root.

```sh
./sdk/ios/scripts/check.sh
```

The script runs `swift format lint`, `swift build`, `swift test` on macOS, and builds the `Path-Package` scheme for the generic iOS Simulator destination. The GitHub Actions workflow runs the same script on pushes to `main` and on pull requests that touch the package or its workflow.
