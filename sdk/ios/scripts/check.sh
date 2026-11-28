#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."

swift format lint --strict --recursive Package.swift Sources Tests
swift build
swift test
xcodebuild -scheme Path-Package -destination 'generic/platform=iOS Simulator' \
  -derivedDataPath .build/xcode build-for-testing
