import Foundation
import Testing

@testable import PathCore

struct EventStoreTests {
  private let start = Date(timeIntervalSince1970: 1_800_000_000)

  private func makeStore(_ configure: (inout QueueLimits) -> Void = { _ in }) throws -> EventStore {
    var limits = QueueLimits()
    configure(&limits)
    let directory = FileManager.default.temporaryDirectory.appendingPathComponent(
      "path-store-\(UUID().uuidString)", isDirectory: true)
    return try StorageLocation.openStore(in: directory, limits: limits)
  }

  private func payload(_ index: Int, size: Int = 10) -> Data {
    Data(String(format: "%0\(size)d", index).utf8)
  }

  @Test func dropsOldestEventsBeyondTheCountCap() throws {
    let store = try makeStore { $0.maxEvents = 3 }
    for index in 0..<5 {
      try store.append(payload(index), createdAt: start)
      try store.enforceCaps()
    }
    #expect(store.count == 3)
    #expect(try store.allPayloads() == [payload(2), payload(3), payload(4)])
  }

  @Test func dropsOldestEventsBeyondTheByteCap() throws {
    let store = try makeStore { $0.maxBytes = 25 }
    for index in 0..<4 {
      try store.append(payload(index), createdAt: start)
    }
    #expect(try store.enforceCaps() == 2)
    #expect(store.bytes == 20)
    #expect(try store.allPayloads() == [payload(2), payload(3)])
  }

  @Test func purgesEventsOlderThanSevenDays() throws {
    let store = try makeStore()
    try store.append(payload(0), createdAt: start - 8 * 24 * 3600)
    try store.append(payload(1), createdAt: start - 6 * 24 * 3600)
    #expect(try store.purgeExpired(now: start) == 1)
    #expect(try store.allPayloads() == [payload(1)])
  }

  @Test func keepsTheBatchIDUntilTheRowsAreReleased() throws {
    let store = try makeStore()
    for index in 0..<5 {
      try store.append(payload(index), createdAt: start)
    }
    var counter = 0
    let makeID: () -> String = {
      counter += 1
      return "batch-\(counter)"
    }
    let first = try #require(try store.nextBatch(maxEvents: 3, maxBytes: .max, makeID: makeID))
    #expect(first.id == "batch-1")
    #expect(first.payloads == [payload(0), payload(1), payload(2)])

    let retried = try #require(try store.nextBatch(maxEvents: 3, maxBytes: .max, makeID: makeID))
    #expect(retried == first)

    try store.delete(rowIDs: [first.rowIDs[0]])
    try store.release(rowIDs: Array(first.rowIDs.dropFirst()))
    let next = try #require(try store.nextBatch(maxEvents: 10, maxBytes: .max, makeID: makeID))
    #expect(next.id == "batch-2")
    #expect(next.payloads == [payload(1), payload(2), payload(3), payload(4)])
    #expect(store.count == 4)
  }

  @Test func capsBatchBytesButAlwaysTakesOneEvent() throws {
    let store = try makeStore()
    for index in 0..<3 {
      try store.append(payload(index, size: 100), createdAt: start)
    }
    let small = try #require(try store.nextBatch(maxEvents: 50, maxBytes: 10, makeID: { "a" }))
    #expect(small.rowIDs.count == 1)
    try store.release(rowIDs: small.rowIDs)
    let two = try #require(try store.nextBatch(maxEvents: 50, maxBytes: 202, makeID: { "b" }))
    #expect(two.rowIDs.count == 2)
  }

  @Test func returnsNilWhenEmptyAndDeletesEverything() throws {
    let store = try makeStore()
    #expect(try store.nextBatch(maxEvents: 50, maxBytes: .max, makeID: { "x" }) == nil)
    try store.append(payload(0), createdAt: start)
    try store.deleteAllEvents()
    #expect(store.count == 0)
    #expect(try store.allPayloads().isEmpty)
  }

  @Test func recreatesAnUnreadableDatabase() throws {
    let directory = FileManager.default.temporaryDirectory.appendingPathComponent(
      "path-corrupt-\(UUID().uuidString)", isDirectory: true)
    try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
    let file = directory.appendingPathComponent(StorageLocation.databaseName)
    try Data(repeating: 0x42, count: 4096).write(to: file)

    let store = try StorageLocation.openStore(in: directory, limits: QueueLimits())
    try store.append(payload(0), createdAt: start)
    #expect(store.count == 1)
    let values = try directory.resourceValues(forKeys: [.isExcludedFromBackupKey])
    #expect(values.isExcludedFromBackup == true)
  }

  @Test func keepsTheDatabaseWhenItCannotBeOpenedForOtherReasons() throws {
    let directory = FileManager.default.temporaryDirectory.appendingPathComponent(
      "path-locked-\(UUID().uuidString)", isDirectory: true)
    defer { try? FileManager.default.removeItem(at: directory) }
    let store = try StorageLocation.openStore(in: directory, limits: QueueLimits())
    try store.append(payload(0), createdAt: start)
    let file = directory.appendingPathComponent(StorageLocation.databaseName)
    let manager = FileManager.default
    // Unreadable, as when file protection locks it before first unlock.
    try manager.setAttributes([.posixPermissions: 0o000], ofItemAtPath: file.path)
    defer { try? manager.setAttributes([.posixPermissions: 0o644], ofItemAtPath: file.path) }

    let error = #expect(throws: SQLiteError.self) {
      try StorageLocation.openStore(in: directory, limits: QueueLimits())
    }
    #expect(error?.isCorruption == false)
    try manager.setAttributes([.posixPermissions: 0o644], ofItemAtPath: file.path)
    let reopened = try StorageLocation.openStore(in: directory, limits: QueueLimits())
    #expect(try reopened.allPayloads() == [payload(0)])
    withExtendedLifetime(store) {}
  }

  @Test func classifiesCorruptionByPrimaryResultCode() {
    #expect(SQLiteError(code: 11, operation: "step").isCorruption)
    #expect(SQLiteError(code: 26, operation: "exec").isCorruption)
    #expect(SQLiteError(code: 11 | (1 << 8), operation: "step").isCorruption)
    #expect(!SQLiteError(code: 14, operation: "open").isCorruption)
    #expect(!SQLiteError(code: 10, operation: "step").isCorruption)
    #expect(!SQLiteError(code: 13, operation: "step").isCorruption)
  }

  @Test func configuresTheConnectionToScrubDeletedRowsAndBoundTheJournal() throws {
    let store = try makeStore()
    func pragma(_ name: String) throws -> Int64 {
      let statement = try store.database.prepare("PRAGMA \(name)")
      #expect(try statement.step())
      return statement.int64(at: 0)
    }
    #expect(try pragma("secure_delete") == 1)
    #expect(try pragma("journal_size_limit") == 1_048_576)
  }

  @Test func deletingAllEventsLeavesNoPayloadBytesOnDisk() throws {
    let directory = FileManager.default.temporaryDirectory.appendingPathComponent(
      "path-scrub-\(UUID().uuidString)", isDirectory: true)
    defer { try? FileManager.default.removeItem(at: directory) }
    let store = try StorageLocation.openStore(in: directory, limits: QueueLimits())
    let secret = Data("secret-\(UUID().uuidString)".utf8)
    for _ in 0..<20 {
      try store.append(secret + Data(repeating: 0x20, count: 2000), createdAt: start)
    }
    let file = directory.appendingPathComponent(StorageLocation.databaseName)
    func onDisk() throws -> Bool {
      try ["", "-wal"].contains { suffix in
        let url = URL(fileURLWithPath: file.path + suffix)
        guard FileManager.default.fileExists(atPath: url.path) else { return false }
        return try Data(contentsOf: url).range(of: secret) != nil
      }
    }
    #expect(try onDisk())

    try store.deleteAllEvents()
    #expect(try !onDisk())
    let wal = try FileManager.default.attributesOfItem(atPath: file.path + "-wal")
    #expect((wal[.size] as? Int) == 0)
  }

  @Test func resetsAStatementAfterPartialUse() throws {
    let store = try makeStore()
    for index in 0..<3 {
      try store.append(payload(index), createdAt: start)
    }
    let statement = try store.database.prepare("SELECT id FROM events ORDER BY id")
    #expect(try statement.step())
    #expect(statement.isBusy)
    statement.reset()
    #expect(!statement.isBusy)
    #expect(try statement.step() && statement.int64(at: 0) == 1)
    try statement.run()
    #expect(!statement.isBusy)
  }

  @Test func storesKeyValues() throws {
    let store = try makeStore()
    #expect(try store.value(forKey: "k") == nil)
    try store.setValue(Data("one".utf8), forKey: "k")
    try store.setValue(Data("two".utf8), forKey: "k")
    #expect(try store.value(forKey: "k") == Data("two".utf8))
  }
}
