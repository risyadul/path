import Foundation
import Testing

@testable import PathCore

/// `screen()` keeps the screen context current even while nothing is recorded (Android parity).
struct ScreenStateTests {
  @Test func screenWhileRemotelyDisabledUpdatesTheContextButSendsNothing() throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("Start", properties: [:]))
    harness.engine.inspect { $0.isRemotelyDisabled = true }
    harness.engine.submit(.screen("Home", properties: [:]))
    harness.engine.submit(.screen("Cart", properties: [:]))
    #expect(harness.pendingCount() == 1)

    harness.engine.inspect { $0.isRemotelyDisabled = false }
    harness.engine.submit(.track("Checkout", properties: [:]))
    let events = try harness.pendingEvents()
    #expect(events.map { $0["event"] as? String } == ["Start", "Checkout"])
    let screen = try #require(events[1]["screen"] as? [String: Any])
    #expect(screen["name"] as? String == "Cart")
    #expect(screen["seq"] as? Int == 1)
    #expect(screen["previous"] as? String == "Home")
  }

  @Test func screenWhileOptedOutIsSavedForLaterEvents() throws {
    let harness = EngineHarness()
    harness.setUp(optIn: false)
    harness.engine.submit(.screen("Home", properties: [:]))
    harness.engine.submit(.screen("Cart", properties: [:]))
    harness.engine.submit(.screen("", properties: [:]))
    #expect(harness.pendingCount() == 0)
    #expect(harness.batchRequests.isEmpty)

    let relaunch = EngineHarness(directory: harness.directory)
    relaunch.setUp()
    relaunch.engine.submit(.track("A", properties: [:]))
    let event = try #require(try relaunch.pendingEvents().first)
    #expect((event["screen"] as? [String: Any])?["name"] as? String == "Cart")
    withExtendedLifetime(harness) {}
  }
}
