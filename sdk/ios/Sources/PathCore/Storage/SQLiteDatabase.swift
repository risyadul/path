import Foundation
import SQLite3

package struct SQLiteError: Error, CustomStringConvertible {
  package let code: Int32
  package let operation: String

  package var description: String { "SQLite \(operation) failed with code \(code)" }

  /// The file is damaged or not a database (SQLITE_CORRUPT, SQLITE_NOTADB): reopening will not
  /// help. Every other failure, such as a file locked by data protection, may be temporary.
  package var isCorruption: Bool {
    let primary = code & 0xFF
    return primary == SQLITE_CORRUPT || primary == SQLITE_NOTADB
  }
}

/// A minimal wrapper over the system SQLite library. Not thread-safe: the owner confines it to
/// one serial queue, so the connection is opened without SQLite's own mutexes.
package final class SQLiteDatabase {
  // SQLite copies bound buffers before `sqlite3_bind_*` returns when given SQLITE_TRANSIENT.
  private static let transient = unsafeBitCast(-1, to: sqlite3_destructor_type.self)

  private var handle: OpaquePointer?

  package init(url: URL) throws {
    var flags = SQLITE_OPEN_READWRITE | SQLITE_OPEN_CREATE | SQLITE_OPEN_NOMUTEX
    #if !os(macOS)
      flags |= SQLITE_OPEN_FILEPROTECTION_COMPLETEUNTILFIRSTUSERAUTHENTICATION
    #endif
    var connection: OpaquePointer?
    let code = sqlite3_open_v2(url.path, &connection, flags, nil)
    guard code == SQLITE_OK, let connection else {
      sqlite3_close(connection)
      throw SQLiteError(code: code, operation: "open")
    }
    handle = connection
    sqlite3_busy_timeout(connection, 1000)
  }

  deinit {
    close()
  }

  /// Closes the connection; later calls fail with SQLITE_MISUSE instead of touching the file.
  package func close() {
    guard let handle else { return }
    sqlite3_close_v2(handle)
    self.handle = nil
  }

  /// Rows changed by the most recent INSERT, UPDATE or DELETE.
  package var changes: Int { Int(sqlite3_changes(handle)) }

  package func execute(_ sql: String) throws {
    let code = sqlite3_exec(handle, sql, nil, nil, nil)
    guard code == SQLITE_OK else { throw SQLiteError(code: code, operation: "exec") }
  }

  package func prepare(_ sql: String) throws -> Statement {
    var statement: OpaquePointer?
    let code = sqlite3_prepare_v2(handle, sql, -1, &statement, nil)
    guard code == SQLITE_OK, let statement else {
      sqlite3_finalize(statement)
      throw SQLiteError(code: code, operation: "prepare")
    }
    return Statement(statement)
  }

  /// Runs `body` in a transaction, rolling back if it throws.
  package func transaction<Value>(_ body: () throws -> Value) throws -> Value {
    try execute("BEGIN IMMEDIATE")
    do {
      let value = try body()
      try execute("COMMIT")
      return value
    } catch {
      try? execute("ROLLBACK")
      throw error
    }
  }

  package final class Statement {
    private let statement: OpaquePointer

    fileprivate init(_ statement: OpaquePointer) {
      self.statement = statement
    }

    deinit {
      sqlite3_finalize(statement)
    }

    @discardableResult
    package func bind(_ values: Value...) throws -> Statement {
      sqlite3_reset(statement)
      sqlite3_clear_bindings(statement)
      for (offset, value) in values.enumerated() {
        let index = Int32(offset + 1)
        let code: Int32
        switch value {
        case .integer(let integer):
          code = sqlite3_bind_int64(statement, index, integer)
        case .real(let real):
          code = sqlite3_bind_double(statement, index, real)
        case .text(let text):
          code = sqlite3_bind_text(statement, index, text, -1, SQLiteDatabase.transient)
        case .blob(let data):
          code = data.withUnsafeBytes { buffer in
            sqlite3_bind_blob(
              statement, index, buffer.baseAddress, Int32(buffer.count), SQLiteDatabase.transient)
          }
        case .null:
          code = sqlite3_bind_null(statement, index)
        }
        guard code == SQLITE_OK else { throw SQLiteError(code: code, operation: "bind") }
      }
      return self
    }

    /// Advances to the next row; returns false when the statement is done.
    package func step() throws -> Bool {
      let code = sqlite3_step(statement)
      switch code {
      case SQLITE_ROW:
        return true
      case SQLITE_DONE:
        reset()
        return false
      default:
        reset()
        throw SQLiteError(code: code, operation: "step")
      }
    }

    package func run() throws {
      while try step() {}
    }

    /// Whether the statement is mid-iteration and so holds a read transaction open.
    package var isBusy: Bool { sqlite3_stmt_busy(statement) != 0 }

    /// Ends the current iteration, releasing its read transaction. `step()` does this itself
    /// when the statement finishes or fails; call it after reading only some rows.
    package func reset() {
      sqlite3_reset(statement)
    }

    package func int64(at column: Int32) -> Int64 {
      sqlite3_column_int64(statement, column)
    }

    package func text(at column: Int32) -> String? {
      guard let pointer = sqlite3_column_text(statement, column) else { return nil }
      return String(cString: pointer)
    }

    package func data(at column: Int32) -> Data {
      let count = Int(sqlite3_column_bytes(statement, column))
      guard count > 0, let pointer = sqlite3_column_blob(statement, column) else { return Data() }
      return Data(bytes: pointer, count: count)
    }
  }

  package enum Value {
    case integer(Int64)
    case real(Double)
    case text(String)
    case blob(Data)
    case null
  }
}
