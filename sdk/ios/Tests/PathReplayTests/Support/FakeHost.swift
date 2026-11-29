import Foundation
import PathCore

@testable import PathReplay

/// Stands in for the engine: returns a mutable state and records session touches.
final class FakeHost: ReplayHost, @unchecked Sendable {
  private let lock = NSLock()
  private var stateStorage: ReplayHostState
  private var observer: (@Sendable (RecordedEvent) -> Void)?
  private var touchesStorage: [Date] = []

  init(_ state: ReplayHostState) {
    stateStorage = state
  }

  var state: ReplayHostState {
    get { lock.withLock { stateStorage } }
    set { lock.withLock { stateStorage = newValue } }
  }

  var sessionTouches: [Date] { lock.withLock { touchesStorage } }

  func readState(
    touchingSessionAt date: Date?, _ completion: @escaping @Sendable (ReplayHostState) -> Void
  ) {
    let state = lock.withLock {
      if let date { touchesStorage.append(date) }
      return stateStorage
    }
    completion(state)
  }

  func setEventObserver(_ observer: (@Sendable (RecordedEvent) -> Void)?) {
    lock.withLock { self.observer = observer }
  }

  func emit(_ event: RecordedEvent) {
    lock.withLock { observer }?(event)
  }

  /// A configured, opted-in host with replay enabled for every session on Wi-Fi.
  static func recordingState(host: String) -> ReplayHostState {
    var state = ReplayHostState()
    state.isConfigured = true
    state.isOptedIn = true
    state.endpoint = URL(string: "https://\(host)")
    state.writeKey = "wk_test"
    state.sessionID = "0190a000-0000-7000-8000-000000000001"
    state.anonymousID = "0190a000-0000-7000-8000-00000000000a"
    state.networkType = "wifi"
    state.config.replay.isEnabled = true
    state.config.replay.sampleRate = 1
    state.context = ReplayDeviceContext(
      appVersion: "1.2.3", appBuild: "45", osName: "iOS", osVersion: "18.0",
      deviceModel: "iPhone17,1", sdkName: "path-ios", sdkVersion: "0.1.0")
    return state
  }
}
