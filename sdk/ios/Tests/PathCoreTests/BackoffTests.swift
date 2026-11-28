import Foundation
import Testing

@testable import PathCore

struct BackoffTests {
  /// SplitMix64, so jitter is reproducible.
  private struct SeededGenerator: RandomNumberGenerator {
    var state: UInt64
    mutating func next() -> UInt64 {
      state &+= 0x9E37_79B9_7F4A_7C15
      var value = state
      value = (value ^ (value >> 30)) &* 0xBF58_476D_1CE4_E5B9
      value = (value ^ (value >> 27)) &* 0x94D0_49BB_1331_11EB
      return value ^ (value >> 31)
    }
  }

  @Test func ceilingDoublesFromOneSecondToThirty() {
    let ceilings = (0..<8).map(Backoff.ceiling(forAttempt:))
    #expect(ceilings == [1, 2, 4, 8, 16, 30, 30, 30])
  }

  @Test func delaysAreFullJitterWithinTheCeiling() {
    var generator = SeededGenerator(state: 42)
    var backoff = Backoff()
    var delays: [TimeInterval] = []
    for attempt in 0..<20 {
      let delay = backoff.nextDelay(retryAfter: nil) { Double.random(in: $0, using: &generator) }
      #expect(delay >= 0 && delay <= Backoff.ceiling(forAttempt: attempt))
      delays.append(delay)
    }
    #expect(Set(delays).count > 15)
  }

  @Test func retryAfterIsAFloorCappedAtAnHour() {
    var backoff = Backoff()
    let upper: (ClosedRange<TimeInterval>) -> TimeInterval = { $0.upperBound }
    #expect(backoff.nextDelay(retryAfter: 20, jitter: upper) == 20)
    #expect(backoff.nextDelay(retryAfter: 86_400, jitter: upper) == 3600)
    #expect(backoff.nextDelay(retryAfter: -1, jitter: upper) == 4)
    #expect(backoff.nextDelay(retryAfter: 1, jitter: upper) == 8)
  }

  @Test func clampsAJitterValueOutsideTheRange() {
    var backoff = Backoff()
    #expect(backoff.nextDelay(retryAfter: nil) { _ in 99 } == 1)
    #expect(backoff.nextDelay(retryAfter: nil) { _ in -5 } == 0)
  }

  @Test func resetStartsOver() {
    var backoff = Backoff()
    for _ in 0..<5 { _ = backoff.nextDelay(retryAfter: nil) }
    #expect(backoff.attempt == 5)
    backoff.reset()
    #expect(backoff.attempt == 0)
    #expect(backoff.nextDelay(retryAfter: nil) <= 1)
  }

  @Test func parsesRetryAfterSecondsAndHTTPDates() {
    let now = Date(timeIntervalSince1970: 1_800_000_000)
    #expect(Backoff.retryAfter("30", now: now) == 30)
    #expect(Backoff.retryAfter(" 0 ", now: now) == 0)
    #expect(Backoff.retryAfter("-3", now: now) == nil)
    #expect(Backoff.retryAfter(nil, now: now) == nil)
    #expect(Backoff.retryAfter("Thu, 15 Jan 2027 08:01:00 GMT", now: now) == 60)
    #expect(Backoff.retryAfter("Thu, 15 Jan 2027 07:00:00 GMT", now: now) == 0)
  }
}
