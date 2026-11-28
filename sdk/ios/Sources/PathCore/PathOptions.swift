import Foundation

/// Options for `Path.setup(writeKey:endpoint:options:)`.
public struct PathOptions: Sendable {
  /// Logs SDK activity (event types, counts, HTTP status codes) to the unified log under the
  /// `com.risyadul.path` subsystem. Property values, user IDs and keys are never logged.
  public var debugLogging: Bool

  /// Seconds between automatic uploads while the app is active, from 1 to 3,600. Values outside
  /// that range are clamped to it; a non-finite value uses the default of 15.
  public var flushInterval: TimeInterval

  public init(debugLogging: Bool = false, flushInterval: TimeInterval = 15) {
    self.debugLogging = debugLogging
    self.flushInterval = flushInterval
  }

  static let defaultFlushInterval: TimeInterval = 15
  static let flushIntervalRange: ClosedRange<TimeInterval> = 1...3600

  /// `flushInterval` as the engine uses it.
  package var effectiveFlushInterval: TimeInterval {
    guard flushInterval.isFinite else { return Self.defaultFlushInterval }
    return min(
      max(flushInterval, Self.flushIntervalRange.lowerBound), Self.flushIntervalRange.upperBound)
  }
}
