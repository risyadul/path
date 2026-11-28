import Foundation

/// Locates the repository's `spec/` directory from this source file.
package enum SpecFiles {
  package static let root = URL(fileURLWithPath: #filePath)
    .deletingLastPathComponent()  // PathTestSupport
    .deletingLastPathComponent()  // Tests
    .deletingLastPathComponent()  // sdk/ios
    .deletingLastPathComponent()  // sdk
    .deletingLastPathComponent()  // repository root
    .appendingPathComponent("spec", isDirectory: true)

  package static let schemaDirectory = root.appendingPathComponent("schema/v1", isDirectory: true)
  package static let fixturesDirectory = root.appendingPathComponent("fixtures", isDirectory: true)

  package static func fixtures(_ group: String) throws -> [(name: String, data: Data)] {
    let directory = fixturesDirectory.appendingPathComponent(group, isDirectory: true)
    return try FileManager.default.contentsOfDirectory(atPath: directory.path)
      .filter { $0.hasSuffix(".json") && $0 != "expectations.json" }
      .sorted()
      .map { file in
        let name = String(file.dropLast(".json".count))
        return (name, try Data(contentsOf: directory.appendingPathComponent(file)))
      }
  }

  /// `expectations.json` maps fixture names to the expected failing location.
  package static func expectations(_ group: String) throws -> [String: String] {
    let url = fixturesDirectory.appendingPathComponent("\(group)/expectations.json")
    let object = try JSONSerialization.jsonObject(with: Data(contentsOf: url))
    let entries = object as? [String: [String: Any]] ?? [:]
    return entries.compactMapValues { $0["location"] as? String }
  }
}
