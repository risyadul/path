import Foundation

package struct QueueLimits: Equatable, Sendable {
  package var maxEvents = 10_000
  package var maxBytes = 10_000_000
  package var maxAge: TimeInterval = 7 * 24 * 60 * 60

  package init() {}
}

/// Rows sent together under one `batch_id`. The ID stays with the rows until the collector
/// returns per-event results, so a resend after a network error reuses it, as the spec requires.
package struct PendingBatch: Equatable, Sendable {
  package let id: String
  package let rowIDs: [Int64]
  package let payloads: [Data]
}

/// The disk queue of encoded events plus a small key-value table for SDK state.
package final class EventStore {
  let database: SQLiteDatabase
  private let limits: QueueLimits
  package private(set) var count = 0
  package private(set) var bytes = 0

  package init(database: SQLiteDatabase, limits: QueueLimits = QueueLimits()) throws {
    self.database = database
    self.limits = limits
    try database.execute(
      """
      PRAGMA journal_mode = WAL;
      PRAGMA synchronous = NORMAL;
      PRAGMA secure_delete = ON;
      PRAGMA journal_size_limit = 1048576;
      CREATE TABLE IF NOT EXISTS events (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        created_at REAL NOT NULL,
        size INTEGER NOT NULL,
        payload BLOB NOT NULL,
        batch_id TEXT
      );
      CREATE INDEX IF NOT EXISTS events_batch_id ON events (batch_id);
      CREATE INDEX IF NOT EXISTS events_created_at ON events (created_at);
      CREATE TABLE IF NOT EXISTS kv (key TEXT PRIMARY KEY NOT NULL, value BLOB NOT NULL);
      """)
    try refreshTotals()
  }

  package func close() {
    database.close()
  }

  package func transaction<Value>(_ body: () throws -> Value) throws -> Value {
    try database.transaction(body)
  }

  // MARK: Events

  package func append(_ payload: Data, createdAt: Date) throws {
    try database.prepare("INSERT INTO events (created_at, size, payload) VALUES (?, ?, ?)")
      .bind(.real(createdAt.timeIntervalSince1970), .integer(Int64(payload.count)), .blob(payload))
      .run()
    count += 1
    bytes += payload.count
  }

  /// Drops the oldest events until the queue is within its count and byte caps.
  @discardableResult
  package func enforceCaps() throws -> Int {
    guard count > limits.maxEvents || bytes > limits.maxBytes else { return 0 }
    let rows = try database.prepare("SELECT id, size FROM events ORDER BY id")
    defer { rows.reset() }
    var remainingCount = count
    var remainingBytes = bytes
    var cutoff: Int64?
    while remainingCount > limits.maxEvents || remainingBytes > limits.maxBytes, try rows.step() {
      cutoff = rows.int64(at: 0)
      remainingCount -= 1
      remainingBytes -= Int(rows.int64(at: 1))
    }
    guard let cutoff else { return 0 }
    let before = count
    try database.prepare("DELETE FROM events WHERE id <= ?").bind(.integer(cutoff)).run()
    try refreshTotals()
    return before - count
  }

  /// Drops events captured more than `maxAge` before `now`.
  @discardableResult
  package func purgeExpired(now: Date) throws -> Int {
    let threshold = now.timeIntervalSince1970 - limits.maxAge
    try database.prepare("DELETE FROM events WHERE created_at < ?").bind(.real(threshold)).run()
    let removed = database.changes
    if removed > 0 { try refreshTotals() }
    return removed
  }

  /// Returns the batch left over from an unfinished attempt, or claims the oldest unsent rows.
  package func nextBatch(maxEvents: Int, maxBytes: Int, makeID: () -> String) throws
    -> PendingBatch?
  {
    let existing = try database.prepare(
      "SELECT batch_id FROM events WHERE batch_id IS NOT NULL ORDER BY id LIMIT 1")
    let pendingID = try existing.step() ? existing.text(at: 0) : nil
    existing.reset()
    if let batchID = pendingID {
      let rows = try database.prepare(
        "SELECT id, payload FROM events WHERE batch_id = ? ORDER BY id"
      ).bind(.text(batchID))
      let (rowIDs, payloads) = try collect(rows, maxEvents: .max, maxBytes: .max)
      if !rowIDs.isEmpty {
        return PendingBatch(id: batchID, rowIDs: rowIDs, payloads: payloads)
      }
    }

    let rows = try database.prepare(
      "SELECT id, payload FROM events WHERE batch_id IS NULL ORDER BY id LIMIT ?"
    ).bind(.integer(Int64(max(1, maxEvents))))
    let (rowIDs, payloads) = try collect(rows, maxEvents: max(1, maxEvents), maxBytes: maxBytes)
    guard let first = rowIDs.first, let last = rowIDs.last else { return nil }
    let batchID = makeID()
    try database.prepare(
      "UPDATE events SET batch_id = ? WHERE batch_id IS NULL AND id BETWEEN ? AND ?"
    ).bind(.text(batchID), .integer(first), .integer(last)).run()
    return PendingBatch(id: batchID, rowIDs: rowIDs, payloads: payloads)
  }

  package func delete(rowIDs: [Int64]) throws {
    guard !rowIDs.isEmpty else { return }
    try database.transaction {
      let statement = try database.prepare("DELETE FROM events WHERE id = ?")
      for rowID in rowIDs {
        try statement.bind(.integer(rowID)).run()
      }
    }
    try refreshTotals()
  }

  /// Detaches rows from their batch so the next attempt sends them under a new `batch_id`.
  package func release(rowIDs: [Int64]) throws {
    guard !rowIDs.isEmpty else { return }
    try database.transaction {
      let statement = try database.prepare("UPDATE events SET batch_id = NULL WHERE id = ?")
      for rowID in rowIDs {
        try statement.bind(.integer(rowID)).run()
      }
    }
  }

  /// Deletes every event. With `secure_delete` the freed pages are zeroed, and the checkpoint
  /// truncates the WAL, so no payload bytes stay on disk after an opt-out.
  package func deleteAllEvents() throws {
    try database.execute("DELETE FROM events")
    count = 0
    bytes = 0
    try database.execute("PRAGMA wal_checkpoint(TRUNCATE)")
  }

  package func allPayloads() throws -> [Data] {
    let rows = try database.prepare("SELECT id, payload FROM events ORDER BY id")
    return try collect(rows, maxEvents: .max, maxBytes: .max).payloads
  }

  // MARK: Key-value

  package func value(forKey key: String) throws -> Data? {
    let statement = try database.prepare("SELECT value FROM kv WHERE key = ?").bind(.text(key))
    defer { statement.reset() }
    return try statement.step() ? statement.data(at: 0) : nil
  }

  package func setValue(_ value: Data, forKey key: String) throws {
    try database.prepare("INSERT OR REPLACE INTO kv (key, value) VALUES (?, ?)")
      .bind(.text(key), .blob(value))
      .run()
  }

  // MARK: Private

  private func collect(_ rows: SQLiteDatabase.Statement, maxEvents: Int, maxBytes: Int) throws
    -> (rowIDs: [Int64], payloads: [Data])
  {
    defer { rows.reset() }
    var rowIDs: [Int64] = []
    var payloads: [Data] = []
    var total = 0
    while rowIDs.count < maxEvents, try rows.step() {
      let payload = rows.data(at: 1)
      // Always take the first row so an oversized event cannot block the queue.
      if !rowIDs.isEmpty, total + payload.count + 1 > maxBytes { break }
      total += payload.count + 1
      rowIDs.append(rows.int64(at: 0))
      payloads.append(payload)
    }
    return (rowIDs, payloads)
  }

  private func refreshTotals() throws {
    let statement = try database.prepare("SELECT COUNT(*), COALESCE(SUM(size), 0) FROM events")
    defer { statement.reset() }
    guard try statement.step() else { return }
    count = Int(statement.int64(at: 0))
    bytes = Int(statement.int64(at: 1))
  }
}
