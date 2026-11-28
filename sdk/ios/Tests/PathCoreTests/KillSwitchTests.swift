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
      engine.trip(SQLiteError(code: 10, operation: "step"))
    }
    harness.engine.submit(.track("C", properties: [:]))
    #expect(harness.pendingCount() == 2)
  }

  @Test(arguments: [11, 26])
  func corruptionFoundAfterSetupDeletesTheDatabaseForTheNextLaunch(code: Int32) throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    harness.engine.submit(.optOut)
    harness.engine.inspect { $0.trip(SQLiteError(code: code, operation: "step")) }

    #expect(harness.engine.inspect { $0.isTripped && $0.store == nil })
    let file = harness.directory.appendingPathComponent(StorageLocation.databaseName)
    for suffix in ["", "-wal", "-shm"] {
      #expect(!FileManager.default.fileExists(atPath: file.path + suffix))
    }
    #expect(StorageLocation.hasOptOutMarker(in: harness.directory))

    let relaunch = EngineHarness(directory: harness.directory)
    relaunch.setUp()
    relaunch.engine.submit(.track("B", properties: [:]))
    #expect(relaunch.engine.inspect { !$0.isTripped })
    #expect(try relaunch.pendingEvents().map { $0["event"] as? String } == ["B"])
    withExtendedLifetime(harness) {}
  }

  @Test func optOutIsHonouredAfterTheKillSwitchTrips() throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    harness.engine.inspect { $0.trip(SQLiteError(code: 10, operation: "step")) }

    harness.engine.submit(.optOut)
    #expect(harness.pendingCount() == 0)
    #expect(harness.engine.inspect { !$0.state.isOptedIn })
    #expect(StorageLocation.hasOptOutMarker(in: harness.directory))

    let relaunch = EngineHarness(directory: harness.directory)
    relaunch.setUp(optIn: false)
    #expect(relaunch.engine.inspect { !$0.state.isOptedIn })
    withExtendedLifetime(harness) {}
  }

  @Test func theOptOutMarkerOverridesConsentStoredInTheDatabase() throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    // As if opting out reached the marker but not the database before it failed.
    try StorageLocation.setOptOutMarker(true, in: harness.directory)

    let relaunch = EngineHarness(directory: harness.directory, host: harness.host)
    relaunch.setUp(optIn: false)
    #expect(relaunch.engine.inspect { !$0.state.isOptedIn })
    #expect(relaunch.pendingCount() == 0)
    #expect(relaunch.configRequests.isEmpty)

    relaunch.engine.submit(.optIn)
    #expect(relaunch.engine.inspect { $0.state.isOptedIn })
    #expect(!StorageLocation.hasOptOutMarker(in: harness.directory))
    withExtendedLifetime(harness) {}
  }

  @Test func optOutBeforeSetupOrWhileStorageIsUnavailableWritesTheMarker() throws {
    let first = EngineHarness()
    first.setUp()
    first.engine.submit(.track("A", properties: [:]))
    _ = first.pendingCount()

    let early = EngineHarness(directory: first.directory)
    early.engine.submit(.optOut)
    early.setUp(optIn: false)
    #expect(early.engine.inspect { !$0.state.isOptedIn })
    #expect(early.pendingCount() == 0)

    let locked = EngineHarness()
    try FileManager.default.createDirectory(at: locked.directory, withIntermediateDirectories: true)
    locked.isStorageAvailable = false
    locked.setUp()
    #expect(locked.engine.inspect { $0.deferredSetup != nil })
    locked.isStorageAvailable = true
    locked.engine.submit(.optOut)
    #expect(locked.engine.inspect { $0.store == nil })
    #expect(StorageLocation.hasOptOutMarker(in: locked.directory))
    withExtendedLifetime(first) {}
  }
}
