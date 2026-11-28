import Foundation
import Testing

@testable import PathCore

/// Identity calls behave like the Android SDK (PLAN, cross-SDK alignment).
struct IdentityTests {
  @Test func aliasLinksWithoutAdoptingTheID() throws {
    let harness = EngineHarness()
    harness.setUp()
    let anonymousID = harness.engine.inspect { $0.state.anonymousID }
    harness.engine.submit(.alias("first", previousID: nil))
    harness.engine.submit(.track("After Alias", properties: [:]))
    harness.engine.submit(.identify("user-1", traits: [:]))
    harness.engine.submit(.alias("user-2", previousID: nil))
    harness.engine.submit(.alias("user-3", previousID: "legacy-9"))
    harness.engine.submit(.alias("user-1", previousID: nil))  // links the user to itself
    harness.engine.submit(.alias("", previousID: "legacy-9"))
    harness.engine.submit(.track("After Aliases", properties: [:]))

    let events = try harness.pendingEvents()
    #expect(
      events.map { $0["type"] as? String } == [
        "alias", "track", "identify", "alias", "alias", "track",
      ])
    #expect(events[0]["previous_id"] as? String == anonymousID)
    #expect(events[0]["user_id"] as? String == "first")
    #expect(events[1]["user_id"] is NSNull)
    #expect(events[3]["previous_id"] as? String == "user-1")
    #expect(events[3]["user_id"] as? String == "user-2")
    #expect(events[4]["previous_id"] as? String == "legacy-9")
    #expect(events[4]["user_id"] as? String == "user-3")
    #expect(events[5]["user_id"] as? String == "user-1")
    #expect(Set(events.map { $0["anonymous_id"] as? String }) == [anonymousID])
    #expect(harness.engine.inspect { $0.state.userID } == "user-1")
  }

  @Test func aliasWhileOptedOutChangesNothing() throws {
    let harness = EngineHarness()
    harness.setUp(optIn: false)
    let before = harness.engine.inspect { $0.state }
    harness.engine.submit(.alias("user-1", previousID: nil))
    #expect(harness.engine.inspect { $0.state } == before)
    #expect(harness.pendingCount() == 0)
  }

  @Test func identifyingTheSameUserWithoutTraitsRecordsNothing() throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.identify("user-1", traits: [:]))
    harness.engine.submit(.identify("user-1", traits: [:]))
    harness.engine.submit(.identify("user-1", traits: ["": "dropped"]))
    harness.engine.submit(.identify("user-1", traits: ["plan": "pro"]))

    let events = try harness.pendingEvents()
    #expect(events.map { $0["type"] as? String } == ["identify", "identify"])
    #expect(events[1]["properties"] as? [String: String] == ["plan": "pro"])
  }
}
