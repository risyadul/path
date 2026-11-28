# Path Android SDK

| Module | Scope |
| --- | --- |
| `path-core` | Shared SDK library and the internal main-thread budget meter |
| `path-autocapture` | View and lifecycle autocapture library |
| `path-replay` | Session replay library |
| `path-compose` | Optional Compose integration library with Compose on the compile classpath only |
| `sample` | View-based app that depends on all four SDK modules |
| `benchmark` | Cold-start and scroll frame-timing Macrobenchmarks for the sample |

The SDK libraries have empty public API baselines. Android SDK 23 is the application and library
minimum, and the project compiles and targets API 36. The libraries emit JVM 17 bytecode.
Consumers need an Android build toolchain that supports JVM 17 class files.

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
