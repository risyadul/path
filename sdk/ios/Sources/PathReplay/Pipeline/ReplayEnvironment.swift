import Foundation
import PathCore

/// What replay needs from PathCore's engine; replaced in tests.
protocol ReplayHost: Sendable {
  /// Calls `completion` on any queue. A date first counts as session activity.
  func readState(
    touchingSessionAt date: Date?, _ completion: @escaping @Sendable (ReplayHostState) -> Void)
  func setEventObserver(_ observer: (@Sendable (RecordedEvent) -> Void)?)
}

extension Engine: ReplayHost {
  func readState(
    touchingSessionAt date: Date?, _ completion: @escaping @Sendable (ReplayHostState) -> Void
  ) {
    readReplayState(touchingSessionAt: date, completion)
  }

  func setEventObserver(_ observer: (@Sendable (RecordedEvent) -> Void)?) {
    setRecordedEventObserver(observer)
  }
}

/// Dependencies of the replay pipeline, replaceable in tests.
struct ReplayEnvironment: Sendable {
  var host: any ReplayHost
  /// The SDK storage directory; replay keeps its queue in a `replay` folder inside it.
  var storageDirectory: @Sendable () throws -> URL
  var makeURLSession: @Sendable () -> URLSession
  var now: @Sendable () -> Date = { Date() }
  var jitter: @Sendable (ClosedRange<TimeInterval>) -> TimeInterval = { Double.random(in: $0) }
  var limits = ReplayLimits()
  /// How often the engine state is re-read while the app runs; nil disables the timer.
  var refreshInterval: TimeInterval? = 15
  var log = PathLog(isEnabled: false)

  static func live(debugLogging: Bool) -> ReplayEnvironment {
    ReplayEnvironment(
      host: Engine.shared,
      storageDirectory: { try StorageLocation.defaultDirectory() },
      makeURLSession: { EngineEnvironment.live.makeURLSession() },
      log: PathLog(isEnabled: debugLogging))
  }
}

/// Counters for self-protection and debugging. `maskingRuleFallbacks` is the
/// `path.config.masking_rule_fallback` counter.
struct ReplayStats: Equatable, Sendable {
  var framesReceived = 0
  var framesDeduplicated = 0
  var framesEncoded = 0
  var framesDropped = 0
  var securePlaceholders = 0
  var chunksWritten = 0
  var chunksDiscarded = 0
  var chunksDroppedByCaps = 0
  var chunksUploaded = 0
  var chunksRejected = 0
  var maskingRuleFallbacks = 0
  var storageFailures = 0
  var disabledReason: String?
}
