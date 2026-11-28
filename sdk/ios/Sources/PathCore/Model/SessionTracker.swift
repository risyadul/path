import Foundation

/// Rotates the session after 30 minutes without activity or 24 hours after it started.
package struct SessionTracker: Codable, Equatable, Sendable {
  package static let idleTimeout: TimeInterval = 30 * 60
  package static let maxDuration: TimeInterval = 24 * 60 * 60
  /// Captures from different threads can reach the queue slightly out of order.
  private static let clockTolerance: TimeInterval = 60

  package private(set) var id: String?
  package private(set) var startedAt: Date?
  package private(set) var lastActivityAt: Date?

  package init() {}

  /// Records activity at `date` and returns the current session ID, rotating it if needed.
  @discardableResult
  package mutating func touch(at date: Date, makeID: (Date) -> String = UUIDv7.string(at:))
    -> (id: String, didRotate: Bool)
  {
    if let id, let startedAt, let lastActivityAt, !isExpired(at: date, startedAt, lastActivityAt) {
      self.lastActivityAt = max(lastActivityAt, date)
      return (id, false)
    }
    let newID = makeID(date)
    id = newID
    startedAt = date
    lastActivityAt = date
    return (newID, true)
  }

  package mutating func reset() {
    self = SessionTracker()
  }

  private func isExpired(at date: Date, _ startedAt: Date, _ lastActivityAt: Date) -> Bool {
    date.timeIntervalSince(lastActivityAt) > Self.idleTimeout
      || date.timeIntervalSince(startedAt) > Self.maxDuration
      || date.timeIntervalSince(startedAt) < -Self.clockTolerance
  }
}
