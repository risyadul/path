import Foundation
import Testing

@testable import PathCore

struct EngineBehaviorTests {
  @Test func staysOptedOutByDefaultAndSendsNothing() async throws {
    let harness = EngineHarness()
    harness.setUp(optIn: false)
    harness.engine.submit(.track("A", properties: [:]))
    harness.engine.submit(.screen("Home", properties: [:]))

    #expect(harness.pendingCount() == 0)
    #expect(await harness.engine.flushAndWait() == false)
    #expect(harness.batchRequests.isEmpty)
    #expect(harness.configRequests.isEmpty)
  }

  @Test func optOutDeletesTheQueueAndStopsCapture() throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    #expect(harness.pendingCount() == 1)

    harness.engine.submit(.optOut)
    harness.engine.submit(.track("B", properties: [:]))
    #expect(harness.pendingCount() == 0)
    #expect(harness.engine.inspect { !$0.state.isOptedIn && $0.flushTimer == nil })
  }

  @Test func persistsIdentityAndConsentAcrossLaunches() throws {
    let first = EngineHarness()
    first.setUp()
    first.engine.submit(.identify("user-1", traits: ["plan": "pro"]))
    let saved = first.engine.inspect { $0.state }

    let second = EngineHarness(directory: first.directory)
    second.setUp(optIn: false)
    let restored = second.engine.inspect { $0.state }
    #expect(restored.anonymousID == saved.anonymousID)
    #expect(restored.deviceID == saved.deviceID)
    #expect(restored.userID == "user-1")
    #expect(restored.isOptedIn)
    withExtendedLifetime(first) {}
  }

  @Test func buildsIdentifyAliasAndResetEvents() throws {
    let harness = EngineHarness()
    harness.setUp()
    let anonymousID = harness.engine.inspect { $0.state.anonymousID }
    harness.engine.submit(.alias("first", previousID: nil))
    harness.engine.submit(.identify("user-1", traits: ["plan": "pro"]))
    harness.engine.submit(.alias("user-2", previousID: nil))
    harness.engine.submit(.identify("", traits: [:]))
    harness.engine.submit(.reset)
    harness.engine.submit(.track("After Reset", properties: [:]))

    let events = try harness.pendingEvents()
    #expect(events.map { $0["type"] as? String } == ["alias", "identify", "alias", "track"])
    #expect(events[0]["previous_id"] as? String == anonymousID)
    #expect(events[0]["user_id"] as? String == "first")
    #expect(events[1]["event"] as? String == "$identify")
    #expect(events[1]["properties"] as? [String: String] == ["plan": "pro"])
    #expect(events[2]["previous_id"] as? String == "user-1")
    #expect(events[2]["user_id"] as? String == "user-2")
    #expect(events[3]["user_id"] is NSNull)
    #expect(events[3]["anonymous_id"] as? String != anonymousID)
    let firstDevice = (events[0]["context"] as? [String: Any]).flatMap {
      $0["device"] as? [String: Any]
    }
    let lastDevice = (events[3]["context"] as? [String: Any]).flatMap {
      $0["device"] as? [String: Any]
    }
    #expect(firstDevice?["id"] as? String != lastDevice?["id"] as? String)
  }

  @Test func identifyingADifferentUserStartsAFreshAnonymousIdentity() throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.register(["tier": "gold"]))
    harness.engine.submit(.identify("user-a", traits: [:]))
    harness.engine.submit(.identify("user-a", traits: ["plan": "pro"]))
    harness.engine.submit(.track("As A", properties: [:]))
    harness.engine.submit(.identify("user-b", traits: [:]))
    harness.engine.submit(.track("As B", properties: [:]))

    let events = try harness.pendingEvents()
    let anonymousIDs = events.map { $0["anonymous_id"] as? String }
    let sessions = events.map { $0["session_id"] as? String }
    #expect(
      events.map { $0["user_id"] as? String } == ["user-a", "user-a", "user-a", "user-b", "user-b"])
    // Re-identifying the same user keeps the identity; a different user gets a new one, so
    // the collector cannot merge A's anonymous history into B.
    #expect(Set(anonymousIDs[0...2]).count == 1)
    #expect(anonymousIDs[3] != anonymousIDs[2] && anonymousIDs[3] == anonymousIDs[4])
    #expect(sessions[3] != sessions[2])
    // Like reset(): super properties are cleared, consent is kept.
    #expect(events[2]["properties"] as? [String: String] == ["tier": "gold"])
    #expect(events[4]["properties"] as? [String: String] == [:])
    #expect(harness.engine.inspect { $0.state.isOptedIn })
  }

  @Test func carriesScreenContextAndSuperProperties() throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.register(["tier": "gold", "source": "push"]))
    harness.engine.submit(.track("Before", properties: [:]))
    harness.engine.submit(.screen("Home", properties: [:]))
    harness.engine.submit(.screen("Detail", properties: ["id": "7"]))
    harness.engine.submit(.unregister("source"))
    harness.engine.submit(.track("Tap", properties: ["tier": "event wins"]))

    let events = try harness.pendingEvents()
    let screens = events.map { $0["screen"] as? [String: Any] ?? [:] }
    #expect(screens[0]["name"] as? String == "" && screens[0]["previous"] is NSNull)
    #expect(screens[1]["name"] as? String == "Home" && screens[1]["seq"] as? Int == 0)
    #expect(screens[2]["previous"] as? String == "Home" && screens[2]["seq"] as? Int == 1)
    #expect(events[2]["event"] as? String == "Detail")
    #expect(screens[3]["name"] as? String == "Detail")
    #expect(events[0]["properties"] as? [String: String] == ["tier": "gold", "source": "push"])
    #expect(events[3]["properties"] as? [String: String] == ["tier": "event wins"])
  }

  @Test func eventPropertiesAreNeverCrowdedOutBySuperProperties() throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(
      .register(Dictionary(uniqueKeysWithValues: (0..<300).map { ("s\($0)", "super") })))
    harness.engine.submit(.track("A", properties: ["zz_order": "7"]))

    let properties = try #require(
      try harness.pendingEvents().first?["properties"] as? [String: String])
    #expect(properties.count == 254)
    #expect(properties["zz_order"] == "7")
  }

  @Test func rotatesTheSessionAfterThirtyMinutesIdle() throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    harness.clock.advance(by: 29 * 60)
    harness.engine.submit(.track("B", properties: [:]))
    harness.clock.advance(by: 31 * 60)
    harness.engine.submit(.track("C", properties: [:]))

    let sessions = try harness.pendingEvents().map { $0["session_id"] as? String }
    #expect(sessions[0] == sessions[1])
    #expect(sessions[1] != sessions[2])
  }

  @Test func remoteKillSwitchStopsCaptureAndIsCachedForTheNextLaunch() async throws {
    let harness = EngineHarness()
    harness.configReply = .json(
      200,
      #"{"kill_switch":true,"blocked_app_versions":[],"replay":{},"masking_rules":[]}"#,
      headers: ["ETag": "\"k1\""])
    harness.setUp()
    try await waitFor { harness.engine.inspect { $0.isRemotelyDisabled } }
    harness.engine.submit(.track("A", properties: [:]))
    #expect(harness.pendingCount() == 0)

    let relaunch = EngineHarness(directory: harness.directory, host: harness.host)
    relaunch.configReply = .json(304, "", headers: ["ETag": "\"k1\""])
    relaunch.setUp(optIn: false)
    #expect(relaunch.engine.inspect { $0.isRemotelyDisabled })
    try await waitFor { !relaunch.configRequests.isEmpty }
    #expect(relaunch.configRequests.first?.headers["If-None-Match"] == "\"k1\"")
    let query = relaunch.configRequests.first?.url.query ?? ""
    #expect(query.contains("sdk_name=path-ios") && query.contains("sdk_version="))
    withExtendedLifetime(harness) {}
  }

  @Test func remoteConfigCanReEnableTheSDK() async throws {
    let harness = EngineHarness()
    harness.configReply = .json(200, #"{"kill_switch":false,"blocked_app_versions":[]}"#)
    harness.engine.inspect { engine in
      engine.isRemotelyDisabled = true
    }
    harness.setUp()
    try await waitFor { !harness.engine.inspect { $0.isRemotelyDisabled } }
    harness.engine.submit(.track("A", properties: [:]))
    #expect(harness.pendingCount() == 1)
  }

  @Test func ignoresCallsBeforeSetupAndRepeatedOrInvalidSetup() throws {
    let harness = EngineHarness()
    harness.engine.submit(.track("Early", properties: [:]))
    harness.engine.submit(
      .setup(
        SetupRequest(writeKey: "", endpoint: harness.endpoint, options: PathOptions(), screen: nil))
    )
    #expect(harness.engine.inspect { $0.store == nil })
    harness.setUp()
    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    #expect(harness.pendingCount() == 1)
  }
}

/// Polls `condition` off the SDK queue for up to two seconds.
func waitFor(_ condition: @Sendable () -> Bool) async throws {
  for _ in 0..<200 {
    if condition() { return }
    try await Task.sleep(nanoseconds: 10_000_000)
  }
  Issue.record("Condition not met within two seconds")
}
