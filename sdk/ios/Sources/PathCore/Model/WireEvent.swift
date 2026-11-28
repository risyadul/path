/// One event exactly as `spec/schema/v1/event.json` defines it.
package struct WireEvent: Encodable, Sendable {
  package enum Kind: String, Encodable, Sendable {
    case track, screen, identify, alias, autocapture
    case networkError = "network_error"
  }

  package struct Screen: Encodable, Sendable {
    package let name: String
    package let seq: Int
    package let previous: String?

    package func encode(to encoder: any Encoder) throws {
      var container = encoder.container(keyedBy: CodingKeys.self)
      try container.encode(name, forKey: .name)
      try container.encode(seq, forKey: .seq)
      // Required but nullable, so it must be written as an explicit null.
      try container.encodeNullable(previous, forKey: .previous)
    }

    private enum CodingKeys: String, CodingKey {
      case name, seq, previous
    }
  }

  package let eventID: String
  package let event: String
  package let type: Kind
  package let timestamp: String
  package let anonymousID: String
  package let userID: String?
  package let previousID: String?
  package let sessionID: String
  package let properties: [String: String]
  package let screen: Screen
  package let context: EventContext
  /// Set only on `autocapture` events.
  package var element: WireElement? = nil
  /// Set only on `network_error` events.
  package var network: WireNetwork? = nil

  package func encode(to encoder: any Encoder) throws {
    var container = encoder.container(keyedBy: CodingKeys.self)
    try container.encode(eventID, forKey: .eventID)
    try container.encode(event, forKey: .event)
    try container.encode(type, forKey: .type)
    try container.encode(timestamp, forKey: .timestamp)
    try container.encode(anonymousID, forKey: .anonymousID)
    try container.encodeNullable(userID, forKey: .userID)
    try container.encodeIfPresent(previousID, forKey: .previousID)
    try container.encode(sessionID, forKey: .sessionID)
    try container.encode(properties, forKey: .properties)
    try container.encode(screen, forKey: .screen)
    try container.encode(context, forKey: .context)
    try container.encodeIfPresent(element, forKey: .element)
    try container.encodeIfPresent(network, forKey: .network)
  }

  private enum CodingKeys: String, CodingKey {
    case eventID = "event_id"
    case event, type, timestamp
    case anonymousID = "anonymous_id"
    case userID = "user_id"
    case previousID = "previous_id"
    case sessionID = "session_id"
    case properties, screen, context, element, network
  }
}

/// `context` of an event. Field names match the wire format.
package struct EventContext: Encodable, Equatable, Sendable {
  package struct App: Encodable, Equatable, Sendable {
    package var id: String
    package var version: String
    package var build: String
  }

  package struct Device: Encodable, Equatable, Sendable {
    package var model: String
    package var manufacturer: String
    package var id: String
  }

  package struct OS: Encodable, Equatable, Sendable {
    package var name: String
    package var version: String
  }

  package struct Screen: Encodable, Equatable, Sendable {
    package var width: Double
    package var height: Double
    package var density: Double
  }

  package struct Network: Encodable, Equatable, Sendable {
    package var type: String
    package var carrier: String
  }

  package struct SDK: Encodable, Equatable, Sendable {
    package var name: String
    package var version: String
  }

  package var app: App
  package var device: Device
  package var os: OS
  package var screen: Screen
  package var network: Network
  package var locale: String
  package var sdk: SDK

  package static let placeholder = EventContext(
    app: App(id: "", version: "", build: ""),
    device: Device(model: "", manufacturer: "", id: ""),
    os: OS(name: "", version: ""),
    screen: Screen(width: 0, height: 0, density: 1),
    network: Network(type: "", carrier: ""),
    locale: "",
    sdk: SDK(name: "", version: "")
  )
}

extension KeyedEncodingContainer {
  fileprivate mutating func encodeNullable(_ value: String?, forKey key: Key) throws {
    if let value {
      try encode(value, forKey: key)
    } else {
      try encodeNil(forKey: key)
    }
  }
}
