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
    .target(name: "PathReplay", dependencies: ["PathCore"]),
    // Test-only helpers (JSON Schema validator, spec locator); not part of any product.
    .target(name: "PathTestSupport", path: "Tests/PathTestSupport"),
    .testTarget(name: "PathCoreTests", dependencies: ["PathCore", "PathTestSupport"]),
    .testTarget(
      name: "PathAutocaptureTests",
      dependencies: ["PathAutocapture", "PathCore", "PathTestSupport"]
    ),
    .testTarget(name: "PathReplayTests", dependencies: ["PathReplay"]),
  ],
  swiftLanguageModes: [.v6]
)
