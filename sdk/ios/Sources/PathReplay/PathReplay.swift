import Foundation
import PathCore

/// Options for `PathReplay.install(_:)`.
public struct PathReplayOptions: Sendable {
  /// Logs replay activity (decisions, chunk sizes, HTTP status codes) to the unified log under
  /// the `com.risyadul.path` subsystem. Screen content is never logged.
  public var debugLogging: Bool

  public init(debugLogging: Bool = false) {
    self.debugLogging = debugLogging
  }
}

/// Session replay: masked screenshots of the app window, the touch trail, and screen and event
/// markers, uploaded in chunks to `POST /v1/replay`.
///
/// Replay records only when all of these hold: `Path.setup` ran, the user opted in to
/// analytics (`Path.optIn()`) and to replay (`PathReplay.optIn()`), the remote config enables
/// replay, the session is sampled (sticky per session), the device is on Wi-Fi unless the
/// config allows cellular, and no kill switch is set. Text, inputs, images and web views are
/// masked on the device before anything is encoded; secure text entry is always masked.
///
/// Main-thread cost is bounded: at most `max_fps` captures per second (5 by default), only
/// after the screen changed and while the main thread is idle, each within 4 ms and all Path
/// work within 2% of the main thread. A capture that would not fit is skipped before drawing; one
/// that overruns anyway stops replay on this device for the current app build for seven days.
public enum PathReplay {
  /// Starts replay. Call once on the main thread after `Path.setup`; later calls do nothing.
  @MainActor
  public static func install(_ options: PathReplayOptions = PathReplayOptions()) {
    guard !isInstalled else { return }
    isInstalled = true
    ReplayRuntime.pipeline.setDebugLogging(options.debugLogging)
    #if canImport(UIKit) && !os(watchOS)
      guard !PathKillSwitch.isTripped else { return }
      let recorder = ReplayRecorder(pipeline: ReplayRuntime.pipeline)
      do {
        try recorder.install()
      } catch {
        // A UIKit hook is missing: replay stays off and nothing else is affected.
        PathLog(isEnabled: true).fault("Replay disabled: \(type(of: error))")
        return
      }
      ReplayRuntime.recorder = recorder
    #endif
    ReplayRuntime.pipeline.start()
  }

  /// Gives replay consent. Stored on the device; users start without it. Analytics consent
  /// (`Path.optIn()`) is needed as well.
  public static func optIn() {
    ReplayRuntime.pipeline.setReplayConsent(true)
  }

  /// Withdraws replay consent and deletes every replay chunk not yet sent.
  public static func optOut() {
    ReplayRuntime.pipeline.setReplayConsent(false)
  }

  @MainActor private static var isInstalled = false
}

extension Path {
  /// Same as `PathReplay.optIn()`.
  public static func optInReplay() {
    PathReplay.optIn()
  }

  /// Same as `PathReplay.optOut()`.
  public static func optOutReplay() {
    PathReplay.optOut()
  }
}

/// The process-wide replay objects.
enum ReplayRuntime {
  static let pipeline = ReplayPipeline(
    environment: .live(debugLogging: false),
    callbacks: ReplayPipeline.Callbacks(
      decision: { decision in
        #if canImport(UIKit) && !os(watchOS)
          recorder?.apply(decision)
        #endif
      },
      screenChanged: {
        #if canImport(UIKit) && !os(watchOS)
          recorder?.screenChanged()
        #endif
      }))

  #if canImport(UIKit) && !os(watchOS)
    @MainActor static var recorder: ReplayRecorder?
  #endif
}
