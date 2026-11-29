// swift-tools-version: 6.0

import PackageDescription

let package = Package(
  name: "Path",
  platforms: [.iOS(.v15), .macOS(.v12)],
  products: [
    .library(name: "PathCore", targets: ["PathCore"]),
    .library(name: "PathAutocapture", targets: ["PathAutocapture"]),
    .library(name: "PathReplay", targets: ["PathReplay"]),
  ],
  targets: [
    .target(name: "PathCore", resources: [.copy("PrivacyInfo.xcprivacy")]),
    .target(name: "PathAutocapture", dependencies: ["PathCore"]),
    // Replay reuses autocapture's touch hook and its pathMasked/pathId markers, as on Android.
    .target(
      name: "PathReplay", dependencies: ["PathCore", "PathAutocapture"],
      resources: [.copy("PrivacyInfo.xcprivacy")]),
    // Test-only helpers (JSON Schema validator, spec locator); not part of any product.
    .target(name: "PathTestSupport", path: "Tests/PathTestSupport"),
    .testTarget(name: "PathCoreTests", dependencies: ["PathCore", "PathTestSupport"]),
    .testTarget(
      name: "PathAutocaptureTests",
      dependencies: ["PathAutocapture", "PathCore", "PathTestSupport"]
    ),
    .testTarget(
      name: "PathReplayTests", dependencies: ["PathReplay", "PathAutocapture", "PathCore"]),
  ],
  swiftLanguageModes: [.v6]
)
