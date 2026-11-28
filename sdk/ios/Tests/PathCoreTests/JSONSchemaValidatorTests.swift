import Foundation
import PathTestSupport
import Testing

/// Checks of the test-only validator beyond what the spec fixtures exercise.
struct JSONSchemaValidatorTests {
  private static let id = "https://example.test/names.json"

  private func validator(_ schema: String) throws -> JSONSchemaValidator {
    let directory = FileManager.default.temporaryDirectory.appendingPathComponent(
      "path-schema-\(UUID().uuidString)", isDirectory: true)
    try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: directory) }
    try Data(schema.utf8).write(to: directory.appendingPathComponent("names.json"))
    return try JSONSchemaValidator(directory: directory)
  }

  @Test func evaluatesPropertyNamesAsAFullSubschema() throws {
    let validator = try validator(
      """
      {"$id":"\(Self.id)","type":"object","$defs":{"short":{"maxLength":3}},
       "propertyNames":{"pattern":"^[a-z]+$","$ref":"#/$defs/short"}}
      """)
    let failures = validator.validate(["ab": 1, "Ab": 2, "abcd": 3], schemaID: Self.id)
    #expect(Set(failures.map(\.keyword)) == ["propertyNames/pattern", "propertyNames/maxLength"])
    #expect(failures.allSatisfy { $0.location == "" })
    #expect(validator.validate(["abc": 1], schemaID: Self.id).isEmpty)
  }

  @Test func failsOnUnsupportedKeywordsInsidePropertyNames() throws {
    let validator = try validator(
      #"{"$id":"\#(Self.id)","type":"object","propertyNames":{"contentEncoding":"base64"}}"#)
    let failures = validator.validate(["a": 1], schemaID: Self.id)
    #expect(failures.map(\.keyword) == ["propertyNames/unsupported keyword contentEncoding"])
  }
}
