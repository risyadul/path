import Foundation
import Testing

@testable import PathCore

struct KillSwitchTests {
  @Test func storageFailureTripsTheKillSwitchWithoutCrashing() async throws {
    let file = FileManager.default.temporaryDirectory.appendingPathComponent(
      "path-not-a-directory-\(UUID().uuidString)")
    try Data("x".utf8).write(to: file)
    defer { try? FileManager.default.removeItem(at: file) }
    let harness = EngineHarness(directory: file)

    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    harness.engine.submit(.identify("user", traits: [:]))
    harness.engine.submit(.optOut)

    #expect(harness.engine.inspect { $0.isTripped && $0.store == nil })
    #expect(await harness.engine.flushAndWait() == false)
    #expect(harness.batchRequests.isEmpty)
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
