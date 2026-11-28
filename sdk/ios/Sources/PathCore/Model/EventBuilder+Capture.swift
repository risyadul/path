import Foundation

/// Events recorded by `PathAutocapture`. They carry the current screen context and super
/// properties like `track` events.
extension EventBuilder {
  package static let tapEventName = "$tap"
  package static let longPressEventName = "$long_press"
  package static let networkErrorEventName = "$network_error"

  /// `$tap`, `$long_press`, or `$` and the interaction for other interactions, like Android.
  package static func eventName(for interaction: WireElement.Interaction) -> String {
    switch interaction {
    case .tap: return tapEventName
    case .longPress: return longPressEventName
    case .change, .scroll, .swipe: return "$" + interaction.rawValue
    }
  }

  package func autocapture(
    _ element: WireElement,
    properties: [String: String],
    at date: Date,
    state: inout PathState
  ) -> WireEvent {
    var event = build(
      .autocapture, name: Self.eventName(for: element.interaction),
      properties: merged(properties, state),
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
