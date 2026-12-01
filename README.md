<p align="center">
  <img src="docs/assets/path-icon.png" alt="Path logo: a white branching tree on red" width="128" height="128">
</p>

<h1 align="center">Path</h1>

<p align="center">
  Self-hosted product analytics, autocapture and session replay for Android and iOS apps.
</p>

<p align="center">
  <a href="https://github.com/risyadul/path/actions/workflows/android.yml"><img src="https://github.com/risyadul/path/actions/workflows/android.yml/badge.svg" alt="Android SDK"></a>
  <a href="https://github.com/risyadul/path/actions/workflows/ios.yml"><img src="https://github.com/risyadul/path/actions/workflows/ios.yml/badge.svg" alt="iOS SDK"></a>
  <a href="https://github.com/risyadul/path/actions/workflows/server.yml"><img src="https://github.com/risyadul/path/actions/workflows/server.yml/badge.svg" alt="Server"></a>
  <a href="https://github.com/risyadul/path/actions/workflows/web.yml"><img src="https://github.com/risyadul/path/actions/workflows/web.yml/badge.svg" alt="Web"></a>
  <a href="https://github.com/risyadul/path/actions/workflows/spec.yml"><img src="https://github.com/risyadul/path/actions/workflows/spec.yml/badge.svg" alt="Wire contract"></a>
</p>

Path records what people do in a mobile app and keeps the data on your own servers. One pipeline
covers what usually takes three paid tools: event analytics (like Mixpanel), autocaptured taps and
screens (like Heap), and masked session replay with heatmaps (like Contentsquare). It is built to
run next to those tools first, compare numbers, and replace each one only after it matches
([cutover runbook](docs/cutover.md)).

> **Status:** in active development. The SDKs are at `0.1.0` and are not published to a public
> package registry yet; use them from this repository (see [Add the SDK](#add-the-sdk)).

## Features

- **Product analytics.** `track`, `screen`, `identify`, `alias` and super properties, with
  Insights, Funnels, Retention, a per-user timeline and a Live events view in the dashboard.
- **Autocapture.** Taps, screens and failed HTTP requests on Android (Views, Fragments, Compose) and
  iOS (UIKit). *Defined events* turn captured taps and screens into named events in the dashboard,
  without an app release.
- **Session replay and heatmaps.** Masked screenshots with a touch trail and screen and event
  markers. Text, inputs, images, WebViews, video surfaces and Compose roots are masked on the device
  before anything is stored; secure windows (`FLAG_SECURE`) are never captured.
- **Light on the main thread.** All SDK work on the main thread shares one budget of 5% of each
  second; serialization, compression, storage and upload run in the background. Replay walks the
  view tree in at most 8 ms per frame, skips frames after slow ones, and turns itself off if its
  own cost keeps overrunning.
- **Consent first.** Users start opted out of analytics, replay needs its own opt-in, and a remote
  kill switch can stop collection per app version.

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/architecture/architecture-dark.png">
  <img src="docs/architecture/architecture.png" alt="Path architecture: the Android and iOS SDKs and the dashboard browser reach the self-hosted server through an HAProxy and Caddy edge. The edge routes /v1 ingest to the Go collector, which writes events to ClickHouse and replay chunks to an S3 store and reads write keys from Postgres, and routes /api to the Go query API, which reads ClickHouse, Postgres and the S3 store." width="960">
</picture>

The diagram's source is [`docs/architecture/architecture.html`](docs/architecture/architecture.html)
([dark](docs/architecture/architecture-dark.html)).

- **SDKs** batch events as JSON and upload replay as protobuf chunks. Both formats are defined in
  [`spec/`](spec/README.md), and conformance fixtures there keep the SDKs and the server in step.
- **The collector** checks write keys, validates each event, writes it to ClickHouse, stores replay
  chunks in the S3 store and serves remote config (replay, masking rules, kill switch) to the SDKs.
- **The query API** serves the dashboard with session authentication and read-only, time- and
  memory-capped ClickHouse queries.
- **The dashboard** is a React single-page app served by Caddy from the same origin.

## Repository layout

| Path | Contents |
| --- | --- |
| [`sdk/android`](sdk/android/README.md) | Android SDK: `path-core`, `path-autocapture`, `path-replay`, `path-compose`, a sample app and benchmarks |
| [`sdk/ios`](sdk/ios/README.md) | iOS SDK: Swift package with `PathCore`, `PathAutocapture` and `PathReplay` |
| [`server`](server) | Go services: `collector`, `api`, `migrate`, the optional Mixpanel `parity` job, and integration tests |
| [`web/dashboard`](web/dashboard/README.md) | Dashboard: React, TanStack Router and Query, Vite |
| [`spec`](spec/README.md) | Wire contract: JSON Schemas, OpenAPI documents, replay protobuf and conformance fixtures |
| [`deploy`](deploy/README.md) | Docker Compose stack, ClickHouse and Postgres migrations, smoke test |
| [`docs`](docs) | The [cutover runbook](docs/cutover.md) for moving from Mixpanel, Heap and Contentsquare |

## Quick start

Run the whole stack locally with Docker Compose. You need Docker with the Compose plugin (on macOS,
[Colima](https://github.com/abiosoft/colima) works), plus `curl`, `gzip` and `jq` for the smoke test.

```sh
cp deploy/.env.example deploy/.env   # local defaults; replace every password and key before a public deploy
make -C deploy up
make -C deploy smoke
```

Open <http://127.0.0.1:18080> and sign in with `PATH_BOOTSTRAP_ADMIN_EMAIL` and
`PATH_BOOTSTRAP_ADMIN_PASSWORD` from `deploy/.env`. The SDKs send events to the same address with
`PATH_BOOTSTRAP_WRITE_KEY`. Ports, credentials, object storage and production settings are covered
in [`deploy/README.md`](deploy/README.md).

## Add the SDK

**Android** (API 23+, replay on API 28+). Publish the modules to your local Maven repository with
`./gradlew publishToMavenLocal` in `sdk/android`, add `mavenLocal()` to your repositories, and
depend on `com.risyadul.path:path-core:0.1.0-SNAPSHOT`, plus `path-autocapture` and `path-replay`
at the same version if you use them. `path-compose` is not published yet; include it as a source
module.

```kotlin
class App : Application() {
    override fun onCreate() {
        super.onCreate()
        Path.init(this, PathConfig(writeKey = "wk_…", endpoint = "https://path.example.com"))
        PathAutocapture.install(this)
        PathReplay.install(this)
    }
}

Path.optIn()        // analytics consent; users start opted out
Path.optInReplay()  // separate replay consent
Path.track("Order Created", mapOf("amount" to 120_000))
```

**iOS** (iOS 15+, Swift 6). Add `sdk/ios` as a local Swift package and link the products you need.

```swift
import PathCore

Path.setup(writeKey: "wk_…", endpoint: URL(string: "https://path.example.com")!)
Path.optIn()
Path.track("Order Created", properties: ["shipment_type": "regular"])
```

The full API, autocapture, masking controls and performance notes are in the
[Android](sdk/android/README.md) and [iOS](sdk/ios/README.md) SDK guides.

## Development

| Part | Toolchain | Checks |
| --- | --- | --- |
| Android SDK | JDK 17, Android SDK 36 | `./gradlew build lint ktlintCheck detekt apiCheck` in `sdk/android` |
| iOS SDK | Xcode with Swift 6 | `scripts/check.sh` in `sdk/ios` (format, build, `swift test`, simulator and hosted tests) |
| Server and spec | Go 1.26 | `go test ./...` in `server` and `spec` |
| Dashboard | Node 24.15+, pnpm 11.28.12 | `pnpm lint`, `pnpm typecheck`, `pnpm test`, `pnpm build` in `web/dashboard` |

CI (`.github/workflows`) runs each part's checks on pull requests and pushes to `main` that touch
that part.
Changes to an event or replay payload start in [`spec/`](spec/README.md), so the SDKs, the
collector and the dashboard stay on one contract.
