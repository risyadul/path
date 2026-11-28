import Foundation

/// Options for `Path.setup(writeKey:endpoint:options:)`.
public struct PathOptions: Sendable {
  /// Logs SDK activity (event types, counts, HTTP status codes) to the unified log under the
  /// `com.risyadul.path` subsystem. Property values, user IDs and keys are never logged.
  public var debugLogging: Bool

  /// Seconds between automatic uploads while the app is active. Values below 1 are raised to 1.
  public var flushInterval: TimeInterval

  public init(debugLogging: Bool = false, flushInterval: TimeInterval = 15) {
    self.debugLogging = debugLogging
    self.flushInterval = flushInterval
  }
}
