import Foundation

/// Events recorded by `PathAutocapture`. They carry the current screen context and super
/// properties like `track` events.
extension EventBuilder {
  package static let autocaptureEventName = "$autocapture"
  package static let networkErrorEventName = "$network_error"

  package func autocapture(
    _ element: WireElement,
    properties: [String: String],
    at date: Date,
    state: inout PathState
  ) -> WireEvent {
    var event = build(
      .autocapture, name: Self.autocaptureEventName, properties: merged(properties, state),
      at: date, &state)
    event.element = element
    return event
  }

  package func networkError(
    _ network: WireNetwork,
    properties: [String: String],
    at date: Date,
    state: inout PathState
  ) -> WireEvent {
    var event = build(
      .networkError, name: Self.networkErrorEventName, properties: merged(properties, state),
      at: date, &state)
    event.network = network
    return event
  }
}
