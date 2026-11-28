import Foundation
import Testing

@testable import PathCore

struct KillSwitchTests {
  @Test func unavailableStorageDefersSetupWithoutTrippingTheKillSwitch() async throws {
    let harness = EngineHarness()
    harness.isStorageAvailable = false

    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    harness.engine.submit(.identify("user", traits: [:]))
    #expect(harness.engine.inspect { !$0.isTripped && $0.store == nil })
    #expect(await harness.engine.flushAndWait() == false)
    let ended = await withCheckedContinuation { continuation in
      harness.engine.submit(.background(done: { continuation.resume(returning: true) }))
    }
    #expect(ended)
    // Still unavailable on the next foreground: nothing is lost or tripped.
    harness.engine.submit(.foreground)
    #expect(harness.engine.inspect { !$0.isTripped && $0.store == nil })

    harness.isStorageAvailable = true
    harness.engine.submit(.protectedDataAvailable)
    let events = try harness.pendingEvents()
    #expect(events.map { $0["type"] as? String } == ["track", "identify"])
    #expect(harness.engine.inspect { $0.state.isOptedIn && $0.configuration != nil })
    harness.enqueue(.accepted(2))
    #expect(await harness.engine.flushAndWait())
    #expect(harness.batchRequests.count == 1)
  }

  @Test func aDirectoryThatCannotBeCreatedDefersSetup() async throws {
    let file = FileManager.default.temporaryDirectory.appendingPathComponent(
      "path-not-a-directory-\(UUID().uuidString)")
    try Data("x".utf8).write(to: file)
    defer { try? FileManager.default.removeItem(at: file) }
    let harness = EngineHarness(directory: file)

    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    harness.engine.submit(.foreground)
    #expect(harness.engine.inspect { !$0.isTripped && $0.store == nil })
    #expect(await harness.engine.flushAndWait() == false)
    #expect(harness.batchRequests.isEmpty)
    #expect(try Data(contentsOf: file) == Data("x".utf8))
  }

  @Test func aTrippedEngineStillEndsBackgroundTasks() async throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.inspect { $0.trip(SQLiteError(code: 1, operation: "test")) }

    let ended = await withCheckedContinuation { continuation in
      harness.engine.submit(.background(done: { continuation.resume(returning: true) }))
    }
    #expect(ended)
    harness.engine.submit(.track("A", properties: [:]))
    #expect(harness.engine.inspect { $0.isTripped && $0.flushTimer == nil })
    #expect(harness.pendingCount() == 0)
  }

  @Test func errorsAfterSetupTripTheKillSwitchAndKeepTheQueue() throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    harness.engine.inspect { engine in
      engine.perform(.track("B", properties: [:]), at: Date())
      engine.trip(SQLiteError(code: 11, operation: "step"))
    }
    harness.engine.submit(.track("C", properties: [:]))
    #expect(harness.pendingCount() == 2)
  }
}
