import Foundation
import PathTestSupport
import Testing

@testable import PathCore

/// Validates SDK output against `spec/schema/v1/conformance/*.json` with the test validator,
/// after checking the validator itself against the spec fixtures.
struct ConformanceTests {
  private static let base = "https://github.com/risyadul/path/spec/schema/v1/"
  private static let conformanceEvent = base + "conformance/event.json"
  private static let conformanceBatch = base + "conformance/batch-request.json"
  private static let conformanceElement = base + "conformance/element.json"

  private let validator: JSONSchemaValidator

  init() throws {
    validator = try JSONSchemaValidator(directory: SpecFiles.schemaDirectory)
  }

  private func schemaID(for fixture: String, conformance: Bool) -> String? {
    let kinds = [
      "event": "event.json", "element": "element.json", "batch-request": "batch-request.json",
    ]
    guard let kind = fixture.components(separatedBy: "--").first, let file = kinds[kind] else {
      return nil
    }
    return Self.base + (conformance ? "conformance/" : "") + file
  }

  // MARK: Validator self-checks

  @Test func validatorAcceptsEveryValidFixture() throws {
    var checked = 0
    for (name, data) in try SpecFiles.fixtures("valid") {
      guard let schema = schemaID(for: name, conformance: true) else { continue }
      let failures = try validator.validate(json: data, schemaID: schema)
      #expect(failures.isEmpty, "\(name): \(failures)")
      checked += 1
    }
    #expect(checked >= 15)
  }

  @Test func validatorRejectsForwardCompatibleFixturesAtTheExpectedLocation() throws {
    let expectations = try SpecFiles.expectations("forward-compatible")
    for (name, data) in try SpecFiles.fixtures("forward-compatible") {
      let schema = try #require(schemaID(for: name, conformance: true))
      let live = try validator.validate(
        json: data, schemaID: schema.replacingOccurrences(of: "conformance/", with: ""))
      #expect(live.isEmpty, "\(name) should pass the live schema: \(live)")
      let failures = try validator.validate(json: data, schemaID: schema)
      let location = try #require(expectations[name])
      #expect(failures.contains { $0.location == location }, "\(name): \(failures)")
    }
  }

  @Test func validatorRejectsInvalidFixturesAtTheExpectedLocation() throws {
    let expectations = try SpecFiles.expectations("invalid")
    var checked = 0
    for (name, data) in try SpecFiles.fixtures("invalid") {
      guard let schema = schemaID(for: name, conformance: false) else { continue }
      let failures = try validator.validate(json: data, schemaID: schema)
      let location = try #require(expectations[name], "\(name)")
      #expect(failures.contains { $0.location == location }, "\(name): \(failures)")
      checked += 1
    }
    #expect(checked >= 60)
  }

  // MARK: SDK output

  @Test func producedBatchesAndEventsConform() async throws {
    let harness = EngineHarness()
    harness.setUp()
    let long = String(repeating: "é", count: 400)
    var manyProperties = Dictionary(uniqueKeysWithValues: (0..<300).map { ("p\($0)", "v\($0)") })
    manyProperties[long] = long
    manyProperties[""] = "empty name"
    harness.engine.submit(.register(["plan": "pro"]))
    harness.engine.submit(.track("Order Created", properties: ["shipment_type": "demo"]))
    harness.engine.submit(.track(long, properties: manyProperties))
    harness.engine.submit(.screen("Home", properties: [:]))
    harness.engine.submit(.screen(long, properties: ["from": "home"]))
    harness.engine.submit(.identify(long, traits: ["email_domain": "example.com"]))
    harness.engine.submit(.alias("user-2", previousID: nil))
    harness.engine.submit(.reset)
    harness.engine.submit(.alias("user-3", previousID: nil))
    harness.engine.submit(.track("Emoji 😀", properties: ["😀": "😀"]))
    harness.enqueue(.accepted(8))

    #expect(await harness.engine.flushAndWait())

    let request = try #require(harness.batchRequests.first)
    let json = try Gunzip.decompress(request.body)
    let batchFailures = try validator.validate(json: json, schemaID: Self.conformanceBatch)
    #expect(batchFailures.isEmpty, "\(batchFailures)")

    let envelope = try #require(try JSONSerialization.jsonObject(with: json) as? [String: Any])
    let events = try #require(envelope["events"] as? [Any])
    #expect(events.count == 8)
    for (index, event) in events.enumerated() {
      let failures = validator.validate(event, schemaID: Self.conformanceEvent)
      #expect(failures.isEmpty, "event \(index): \(failures)")
    }
    let types = events.compactMap { ($0 as? [String: Any])?["type"] as? String }
    #expect(types == ["track", "track", "screen", "screen", "identify", "alias", "alias", "track"])
  }

  @Test func eventContextUsesThePathIOSSDKName() throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    let event = try #require(try harness.pendingEvents().first)
    let context = try #require(event["context"] as? [String: Any])
    let sdk = context["sdk"] as? [String: String]
    #expect(sdk == ["name": "path-ios", "version": DeviceContext.sdkVersion])
    let device = context["device"] as? [String: Any]
    #expect(device?["manufacturer"] as? String == "Apple")
    let screen = context["screen"] as? [String: Double]
    #expect(screen == ["width": 390, "height": 844, "density": 3])
    #expect((context["network"] as? [String: String])?["carrier"] == "")
    #expect(validator.validate(event, schemaID: Self.conformanceEvent).isEmpty)
  }
}
