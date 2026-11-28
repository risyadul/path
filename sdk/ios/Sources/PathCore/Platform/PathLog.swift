import os

/// Debug logging. Messages carry event types, counts and status codes only: never property
/// values, user IDs or keys.
package struct PathLog: Sendable {
  private static let logger = Logger(subsystem: "com.risyadul.path", category: "core")

  package var isEnabled: Bool

  package init(isEnabled: Bool) {
    self.isEnabled = isEnabled
  }

  package func debug(_ message: @autoclosure () -> String) {
    guard isEnabled else { return }
    let text = message()
    Self.logger.debug("\(text, privacy: .public)")
  }

  /// Always logged, because a tripped kill switch silently disables analytics.
  package func fault(_ message: String) {
    Self.logger.fault("\(message, privacy: .public)")
  }
}
