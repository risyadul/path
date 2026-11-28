import Foundation

/// Opens the SDK database under Application Support, excluded from device backups.
package enum StorageLocation {
  package static let directoryName = "com.risyadul.path"
  package static let databaseName = "path-v1.sqlite"

  package static func defaultDirectory() throws -> URL {
    let base = try FileManager.default.url(
      for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true)
    return base.appendingPathComponent(directoryName, isDirectory: true)
  }

  /// Opens or creates the store. A database that cannot be opened is deleted and recreated once,
  /// because analytics data is expendable and a stuck queue would silently stop delivery.
  package static func openStore(in directory: URL, limits: QueueLimits) throws -> EventStore {
    var directory = directory
    try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
    var values = URLResourceValues()
    values.isExcludedFromBackup = true
    try directory.setResourceValues(values)

    let url = directory.appendingPathComponent(databaseName)
    do {
      return try EventStore(database: SQLiteDatabase(url: url), limits: limits)
    } catch {
      for suffix in ["", "-wal", "-shm"] {
        try? FileManager.default.removeItem(atPath: url.path + suffix)
      }
      return try EventStore(database: SQLiteDatabase(url: url), limits: limits)
    }
  }
}
