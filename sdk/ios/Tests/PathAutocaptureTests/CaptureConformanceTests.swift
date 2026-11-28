import Foundation
import PathCore
import PathTestSupport
import Testing

@testable import PathAutocapture

/// Events built from autocapture payloads must pass the SDK conformance schema.
struct CaptureConformanceTests {
  private static let eventSchema =
    "https://github.com/risyadul/path/spec/schema/v1/conformance/event.json"

  private let validator: JSONSchemaValidator
  private let date = Date(timeIntervalSince1970: 1_800_000_000)

  init() throws {
    validator = try JSONSchemaValidator(directory: SpecFiles.schemaDirectory)
  }

  private func validate(_ event: WireEvent) throws -> [JSONSchemaValidator.Failure] {
    let encoder = JSONEncoder()
    encoder.outputFormatting = [.withoutEscapingSlashes]
    return try validator.validate(json: encoder.encode(event), schemaID: Self.eventSchema)
  }

  private func builder() -> (EventBuilder, PathState) {
    (EventBuilder(context: .placeholder), PathState.fresh(at: date))
  }

  @Test func autocaptureEventsConformAtTheLimits() throws {
    let long = String(repeating: "é", count: 400)
    let ancestry = (0..<60).map { position in
      CapturedView(
        className: position == 0 ? long : "Container\(position)",
        identifier: position.isMultiple(of: 2) ? long : nil,
        accessibilityLabel: long, text: long, index: position * 1000)
    }
    let captures = [
      TapCapture(
        ancestry: ancestry, reachesRoot: true, pathID: long, x: .nan, y: -1e9,
        frame: CapturedRect(x: -2.5, y: 1e12, width: -4, height: .infinity)),
      TapCapture(
        ancestry: [
          CapturedView(
            className: "UIWindow", identifier: nil, accessibilityLabel: nil,
            text: nil, index: 0)
        ],
        reachesRoot: true, pathID: nil, x: 1, y: 2,
        frame: CapturedRect(x: 0, y: 0, width: 390, height: 844)),
    ]
    var (builder, state) = builder()
    let names: [WireElement.Interaction: String] = [.tap: "$tap", .longPress: "$long_press"]
    for capture in captures {
      for (interaction, name) in names {
        let event = builder.autocapture(
          ElementBuilder.element(from: capture, interaction: interaction),
          properties: TapSignals.properties(isRage: true, isDead: true), at: date, state: &state)
        let failures = try validate(event)
        #expect(failures.isEmpty, "\(failures)")
        #expect(event.type == .autocapture && event.event == name)
      }
    }
  }

  @Test func networkErrorEventsConform() throws {
    let urls = [
      "https://api.example.com", "https://api.example.com//x/1?q=1",
      "https://api.example.com/" + String(repeating: "abc/", count: 500),
    ]
    var (builder, state) = builder()
    for url in urls {
      let made = try #require(
        NetworkErrorEvent.make(
          method: "delete", url: URL(string: url), status: 404,
          durationSeconds: 0.25))
      let event = builder.networkError(
        made.network, properties: made.properties, at: date, state: &state)
      let failures = try validate(event)
      #expect(failures.isEmpty, "\(url): \(failures)")
    }
  }
}
