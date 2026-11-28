import Foundation

/// Opens the SDK database under Application Support, excluded from device backups.
package enum StorageLocation {
  package static let directoryName = "com.risyadul.path"
  package static let databaseName = "path-v1.sqlite"
  package static let optOutMarkerName = "opted-out"
  private static let databaseSuffixes = ["", "-wal", "-shm"]

  package static func defaultDirectory() throws -> URL {
    let base = try FileManager.default.url(
      for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true)
    return base.appendingPathComponent(directoryName, isDirectory: true)
  }

  /// Opens or creates the store. Only a damaged database (SQLITE_CORRUPT or SQLITE_NOTADB) is
  /// deleted and recreated. Any other failure, such as files still locked by data protection
  /// before the first unlock, is thrown with the files left in place so a later attempt can
  /// open them.
  package static func openStore(in directory: URL, limits: QueueLimits) throws -> EventStore {
    try prepare(directory)
    let url = directory.appendingPathComponent(databaseName)
    do {
      return try EventStore(database: SQLiteDatabase(url: url), limits: limits)
    } catch let error as SQLiteError where error.isCorruption {
      deleteDatabase(in: directory)
      return try EventStore(database: SQLiteDatabase(url: url), limits: limits)
    }
  }

  /// Removes the database and its journal files; other files in `directory` stay.
  package static func deleteDatabase(in directory: URL) {
    let path = directory.appendingPathComponent(databaseName).path
    for suffix in databaseSuffixes {
      try? FileManager.default.removeItem(atPath: path + suffix)
    }
  }

  /// Whether the user opted out. Kept outside the database so consent survives a database that
  /// cannot be written or has to be recreated.
  package static func hasOptOutMarker(in directory: URL) -> Bool {
    FileManager.default.fileExists(atPath: markerPath(in: directory))
  }

  package static func setOptOutMarker(_ isPresent: Bool, in directory: URL) throws {
    let manager = FileManager.default
    let path = markerPath(in: directory)
    if isPresent {
      try manager.createDirectory(at: directory, withIntermediateDirectories: true)
      guard manager.createFile(atPath: path, contents: Data()) else {
        throw CocoaError(.fileWriteUnknown)
      }
    } else if manager.fileExists(atPath: path) {
      try manager.removeItem(atPath: path)
    }
  }

  private static func markerPath(in directory: URL) -> String {
    directory.appendingPathComponent(optOutMarkerName).path
  }

  private static func prepare(_ directory: URL) throws {
    var directory = directory
    try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
    var values = URLResourceValues()
    values.isExcludedFromBackup = true
    try directory.setResourceValues(values)
    #if !os(macOS)
      // Readable in the background after the first unlock, even when the app's default class
      // is `complete`. Files created earlier get the same class; SQLite applies it to new ones.
      let attributes: [FileAttributeKey: Any] = [
        .protectionKey: FileProtectionType.completeUntilFirstUserAuthentication
      ]
      let manager = FileManager.default
      try? manager.setAttributes(attributes, ofItemAtPath: directory.path)
      let database = directory.appendingPathComponent(databaseName).path
      for suffix in databaseSuffixes where manager.fileExists(atPath: database + suffix) {
        try? manager.setAttributes(attributes, ofItemAtPath: database + suffix)
      }
    #endif
  }
}
