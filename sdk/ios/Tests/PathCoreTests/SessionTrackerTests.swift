import Foundation
import Testing

@testable import PathCore

struct SessionTrackerTests {
  private let start = Date(timeIntervalSince1970: 1_800_000_000)

  @Test func keepsTheSessionWhileActive() {
    var tracker = SessionTracker()
    let first = tracker.touch(at: start)
    #expect(first.didRotate)
    let second = tracker.touch(at: start + 29 * 60)
    #expect(!second.didRotate)
    #expect(second.id == first.id)
  }

  @Test func rotatesAfterThirtyMinutesIdle() {
    var tracker = SessionTracker()
    let first = tracker.touch(at: start)
    #expect(!tracker.touch(at: start + SessionTracker.idleTimeout).didRotate)
    let rotated = tracker.touch(at: start + 2 * SessionTracker.idleTimeout + 1)
    #expect(rotated.didRotate)
    #expect(rotated.id != first.id)
    #expect(tracker.startedAt == start + 2 * SessionTracker.idleTimeout + 1)
  }

  @Test func rotatesAfterTwentyFourHoursEvenWhenActive() {
    var tracker = SessionTracker()
    let first = tracker.touch(at: start).id
    var date = start
    for _ in 0..<100 {
      date += 20 * 60
      if tracker.touch(at: date).didRotate { break }
    }
    #expect(tracker.id != first)
    #expect(date > start + SessionTracker.maxDuration)
  }

  @Test func toleratesSlightlyOutOfOrderCapturesButNotLargeClockJumpsBack() {
    var tracker = SessionTracker()
    let first = tracker.touch(at: start).id
    #expect(tracker.touch(at: start - 5).id == first)
    #expect(tracker.lastActivityAt == start)
    #expect(tracker.touch(at: start - 3600).didRotate)
  }

  @Test func usesUUIDv7AndResets() throws {
    var tracker = SessionTracker()
    let id = tracker.touch(at: start).id
    #expect(id.dropFirst(14).first == "7")
    tracker.reset()
    #expect(tracker.id == nil)
    #expect(tracker.touch(at: start).didRotate)
  }

  @Test func screenSequenceRestartsWithTheSession() {
    var screen = ScreenState()
    screen.enter("Home")
    #expect(screen.seq == 0 && screen.previous == nil)
    screen.enter("Detail")
    #expect(screen.seq == 1 && screen.previous == "Home")
    screen.startSession()
    #expect(screen.name == "Detail" && screen.seq == 0 && screen.previous == nil)
    screen.enter("Cart")
    #expect(screen.seq == 1 && screen.previous == "Detail")
  }
}
