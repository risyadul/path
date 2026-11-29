#!/usr/bin/env bash
# Runs PathReplayTests inside a minimal UIKit host app on an iOS Simulator, so the tests that
# need a UIApplication (drawHierarchy captures, SwiftUI rendering) run as well.
#
# Swift packages cannot declare app targets, so the host (scripts/ios-test-host) is compiled
# with swiftc, wrapped in an ad-hoc signed .app, installed with simctl, and launched with the
# test bundle's path; it loads the bundle and calls Swift Testing's entry point. Expects the
# simulator build from scripts/test-ios-simulator.sh. Set PATH_IOS_SIMULATOR to a device UDID.
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."

developer_dir="$(xcode-select -p)"
platform="$developer_dir/Platforms/iPhoneSimulator.platform/Developer"
products="$PWD/.build/xcode/Build/Products/Debug-iphonesimulator"
sdk="$(xcrun --sdk iphonesimulator --show-sdk-path)"
app=".build/ios-test-host/PathTestHost.app"
bundle_id="com.risyadul.path.testhost"

device="${PATH_IOS_SIMULATOR:-}"
if [[ -z "$device" ]]; then
  device="$(xcrun simctl list devices available |
    grep -m1 -oE 'iPhone[^(]*\(([0-9A-F-]{36})\)' | grep -oE '[0-9A-F-]{36}' || true)"
fi
if [[ -z "$device" ]]; then
  echo "No available iPhone simulator; set PATH_IOS_SIMULATOR to a device UDID." >&2
  exit 1
fi

rm -rf "$app"
mkdir -p "$app"
xcrun --sdk iphonesimulator swiftc -parse-as-library -swift-version 6 \
  -target "$(uname -m)-apple-ios15.0-simulator" -sdk "$sdk" \
  -F "$platform/Library/Frameworks" -Xlinker -rpath -Xlinker "$platform/Library/Frameworks" \
  scripts/ios-test-host/main.swift -o "$app/PathTestHost"
cp scripts/ios-test-host/Info.plist "$app/Info.plist"
codesign --force --sign - "$app" >/dev/null

xcrun simctl boot "$device" 2>/dev/null || true
xcrun simctl bootstatus "$device" -b >/dev/null
xcrun simctl install "$device" "$app"

log=".build/ios-hosted-PathReplayTests.log"
SIMCTL_CHILD_DYLD_FRAMEWORK_PATH="$products:$products/PackageFrameworks:$platform/Library/Frameworks" \
  SIMCTL_CHILD_DYLD_LIBRARY_PATH="$products:$platform/usr/lib" \
  SIMCTL_CHILD_PATH_TEST_BUNDLE="$products/PathReplayTests.xctest" \
  xcrun simctl launch --console-pty --terminate-running-process "$device" "$bundle_id" 2>&1 |
  tee "$log"
grep -q "Test run with .* passed" "$log"
