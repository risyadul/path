#!/usr/bin/env bash
# Runs PathAutocaptureTests and PathReplayTests (UIKit code paths) on an iOS Simulator.
#
# The test bundle is built with xcodebuild and run with `simctl spawn … xctest` rather than
# `xcodebuild test`, because Swift packages have no host app and the IDE runner connection is
# unreliable on some machines. Set PATH_IOS_SIMULATOR to a device UDID to pick the simulator.
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."

developer_dir="$(xcode-select -p)"
platform="$developer_dir/Platforms/iPhoneSimulator.platform/Developer"
products="$PWD/.build/xcode/Build/Products/Debug-iphonesimulator"

device="${PATH_IOS_SIMULATOR:-}"
if [[ -z "$device" ]]; then
  device="$(xcrun simctl list devices available |
    grep -m1 -oE 'iPhone[^(]*\(([0-9A-F-]{36})\)' | grep -oE '[0-9A-F-]{36}' || true)"
fi
if [[ -z "$device" ]]; then
  echo "No available iPhone simulator; set PATH_IOS_SIMULATOR to a device UDID." >&2
  exit 1
fi

xcodebuild -scheme Path-Package -destination "id=$device" \
  -derivedDataPath .build/xcode build-for-testing -quiet

xcrun simctl boot "$device" 2>/dev/null || true
xcrun simctl bootstatus "$device" -b >/dev/null

for bundle in PathAutocaptureTests PathReplayTests; do
  log=".build/ios-simulator-$bundle.log"
  SIMCTL_CHILD_DYLD_FRAMEWORK_PATH="$products:$products/PackageFrameworks:$platform/Library/Frameworks" \
    SIMCTL_CHILD_DYLD_LIBRARY_PATH="$products:$platform/usr/lib" \
    xcrun simctl spawn "$device" "$platform/Library/Xcode/Agents/xctest" \
    "$products/$bundle.xctest" 2>&1 | tee "$log"
  grep -q "^✔ Test run with" "$log"
done
