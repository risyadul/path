#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."

swift format lint --strict --recursive Package.swift Sources Tests scripts/ios-test-host
swift build
swift test
xcodebuild -scheme Path-Package -destination 'generic/platform=iOS Simulator' \
  -derivedDataPath .build/xcode build-for-testing
# UIKit capture paths only compile for iOS, so their tests run on a simulator.
./scripts/test-ios-simulator.sh
# The replay tests again inside a host app, where drawHierarchy and SwiftUI rendering work.
./scripts/test-ios-hosted.sh
