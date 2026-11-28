import Foundation
import PathTestSupport
import Testing

@testable import PathCore

/// The commands `PathAutocapture` submits: queued like `track`, only while opted in, and
/// conforming to the SDK schema.
struct CaptureCommandTests {
  private static let eventSchema =
    "https://github.com/risyadul/path/spec/schema/v1/conformance/event.json"

  private let element = WireElement(
    selector: "[root]>UIView:eq(0)>UIButton:eq(1)#pay",
    nodes: [
      .init(className: "UIButton", resID: "pay", accessibilityLabel: "Pay", text: "Pay", index: 1),
      .init(className: "UIView", resID: nil, accessibilityLabel: nil, text: nil, index: 0),
    ],
    pathID: "checkout.pay", x: 12.5, y: 8, bounds: .init(x: 16, y: 700, w: 358, h: 48),
    interaction: .tap)
  private let network = WireNetwork(
    method: "GET", path: "/v1/orders/:id", status: 404, durationMilliseconds: 12.25)

  @Test func captureEventsAreQueuedWithScreenContextAndConform() throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.register(["plan": "pro"]))
    harness.engine.submit(.screen("Checkout", properties: [:]))
    let element = element
    harness.engine.submit(.autocapture(properties: ["$dead_tap": "true"], element: { element }))
    harness.engine.submit(.networkError(network, properties: ["$host": "api.example.com"]))
    let longPress = {
      var element = element
      element.interaction = .longPress
      return element
    }()
    harness.engine.submit(.autocapture(properties: [:], element: { longPress }))

    let events = try harness.pendingEvents()
    #expect(
      events.compactMap { $0["type"] as? String } == [
        "screen", "autocapture", "network_error", "autocapture",
      ])
    #expect(
      events.compactMap { $0["event"] as? String } == [
        "Checkout", "$tap", "$network_error", "$long_press",
      ])
    let validator = try JSONSchemaValidator(directory: SpecFiles.schemaDirectory)
    for event in events {
      let failures = validator.validate(event, schemaID: Self.eventSchema)
      #expect(failures.isEmpty, "\(failures)")
    }
    let tap = events[1]
    #expect((tap["screen"] as? [String: Any])?["name"] as? String == "Checkout")
    #expect(tap["properties"] as? [String: String] == ["$dead_tap": "true", "plan": "pro"])
    #expect((tap["element"] as? [String: Any])?["path_id"] as? String == "checkout.pay")
    #expect(events[2]["element"] == nil)
    #expect((events[2]["network"] as? [String: Any])?["status"] as? Int == 404)
  }

  @Test func nothingIsQueuedWhileOptedOutOrWhenTheElementIsDropped() throws {
    let harness = EngineHarness()
    harness.setUp(optIn: false)
    let element = element
    harness.engine.submit(.autocapture(properties: [:], element: { element }))
    harness.engine.submit(.networkError(network, properties: [:]))
    harness.engine.submit(.optIn)
    harness.engine.submit(.autocapture(properties: [:], element: { nil }))
    #expect(harness.pendingCount() == 0)
  }
}
