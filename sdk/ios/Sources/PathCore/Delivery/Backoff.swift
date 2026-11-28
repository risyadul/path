import Foundation

/// Full-jitter exponential backoff: each delay is uniform in `0...min(30 s, 1 s × 2^attempt)`.
/// A server `Retry-After` raises the delay to at least that value, capped at one hour.
package struct Backoff: Equatable, Sendable {
  package static let baseDelay: TimeInterval = 1
  package static let maxDelay: TimeInterval = 30
  package static let maxRetryAfter: TimeInterval = 60 * 60
  private static let maxExponent = 16

  package private(set) var attempt = 0

  package init() {}

  /// `jitter` picks a value in the given range; production uses a uniform random draw.
  package mutating func nextDelay(
    retryAfter: TimeInterval?,
    jitter: (ClosedRange<TimeInterval>) -> TimeInterval = { Double.random(in: $0) }
  ) -> TimeInterval {
    let ceiling = Self.ceiling(forAttempt: attempt)
    attempt = min(attempt + 1, Self.maxExponent)
    let jittered = min(max(jitter(0...ceiling), 0), ceiling)
    guard let retryAfter, retryAfter.isFinite, retryAfter > 0 else { return jittered }
    return max(jittered, min(retryAfter, Self.maxRetryAfter))
  }

  package mutating func reset() {
    attempt = 0
  }

  package static func ceiling(forAttempt attempt: Int) -> TimeInterval {
    min(maxDelay, baseDelay * pow(2, Double(min(attempt, maxExponent))))
  }

  /// Parses `Retry-After` as delta seconds or an HTTP date.
  package static func retryAfter(_ header: String?, now: Date) -> TimeInterval? {
    guard let header = header?.trimmingCharacters(in: .whitespaces), !header.isEmpty else {
      return nil
    }
    if let seconds = Int(header) {
      return seconds >= 0 ? TimeInterval(seconds) : nil
    }
    let formatter = DateFormatter()
    formatter.locale = Locale(identifier: "en_US_POSIX")
    formatter.timeZone = TimeZone(identifier: "GMT")
    formatter.dateFormat = "EEE, dd MMM yyyy HH:mm:ss zzz"
    guard let date = formatter.date(from: header) else { return nil }
    return max(0, date.timeIntervalSince(now))
  }
}
