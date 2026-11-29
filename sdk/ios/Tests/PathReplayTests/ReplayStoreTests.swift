import Foundation
import Testing

@testable import PathReplay

@Suite("Replay disk queue")
struct ReplayStoreTests {
  private let parent = FileManager.default.temporaryDirectory
    .appendingPathComponent("path-replay-store-\(UUID().uuidString)", isDirectory: true)
  private let now = Date(timeIntervalSince1970: 1_732_800_000)

  private func store(_ limits: ReplayLimits = ReplayLimits()) throws -> ReplayStore {
    try ReplayStore(parent: parent, limits: limits)
  }

  private func milliseconds(_ offset: TimeInterval) -> Int64 {
    Int64((now.timeIntervalSince1970 + offset) * 1000)
  }

  @Test func keepsChunksOrderedAcrossReopen() throws {
    let first = try store()
    try first.append(
      Data(count: 10), startedAtMs: milliseconds(-5), sessionID: "s", chunkIndex: 1, now: now)
    try first.append(
      Data(count: 20), startedAtMs: milliseconds(-60), sessionID: "s", chunkIndex: 0, now: now)
    let reopened = try store()
    #expect(reopened.chunks.map(\.bytes) == [20, 10])
    #expect(reopened.totalBytes == 30)
    let values = try reopened.directory.resourceValues(forKeys: [.isExcludedFromBackupKey])
    #expect(values.isExcludedFromBackup == true)
  }

  @Test func enforcesTheByteCapOldestFirst() throws {
    var limits = ReplayLimits()
    limits.maxQueueBytes = 250
    let store = try store(limits)
    for index in 0..<4 {
      try store.append(
        Data(count: 100), startedAtMs: milliseconds(Double(index)), sessionID: "s",
        chunkIndex: UInt64(index), now: now)
    }
    #expect(store.chunks.count == 2)
    #expect(store.chunks.map(\.startedAtMs) == [milliseconds(2), milliseconds(3)])
    #expect(store.totalBytes <= 250)
  }

  @Test func dropsChunksPastTheAgeCap() throws {
    let store = try store()
    try store.append(
      Data(count: 5), startedAtMs: milliseconds(-8 * 86_400), sessionID: "s", chunkIndex: 0,
      now: now)
    try store.append(
      Data(count: 5), startedAtMs: milliseconds(-6 * 86_400), sessionID: "s", chunkIndex: 1,
      now: now)
    #expect(store.chunks.count == 1)
    #expect(store.enforceCaps(now: now.addingTimeInterval(2 * 86_400)) == 1)
    #expect(store.chunks.isEmpty)
  }

  @Test func chunkIndexesArePerSessionAndPersisted() throws {
    let store = try store()
    #expect(try store.takeChunkIndex(for: "a") == 0)
    #expect(try store.takeChunkIndex(for: "a") == 1)
    #expect(try self.store().takeChunkIndex(for: "a") == 2)
    #expect(try store.takeChunkIndex(for: "b") == 0)
  }

  @Test func consentIsPersistedAndDeleteAllKeepsIt() throws {
    let store = try store()
    #expect(!store.isReplayOptedIn)
    try store.setReplayOptedIn(true)
    try store.append(
      Data(count: 5), startedAtMs: milliseconds(0), sessionID: "s", chunkIndex: 0, now: now)
    #expect(try self.store().isReplayOptedIn)
    store.deleteAll()
    #expect(store.chunks.isEmpty)
    #expect(try self.store().chunks.isEmpty)
    #expect(store.isReplayOptedIn)
    try store.setReplayOptedIn(false)
    #expect(try !self.store().isReplayOptedIn)
  }
}
