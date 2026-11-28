/// `element` of an autocapture event, as `spec/schema/v1/element.json` defines it.
///
/// Built off the main thread by `PathAutocapture`; values must already respect the schema
/// limits (the builder in `PathAutocapture` applies them).
package struct WireElement: Encodable, Equatable, Sendable {
  package enum Interaction: String, Encodable, Sendable {
    case tap
    case longPress = "long_press"
    case change, scroll, swipe
  }

  package struct Node: Encodable, Equatable, Sendable {
    package var className: String
    package var resID: String?
    package var accessibilityLabel: String?
    package var text: String?
    package var index: Int

    package init(
      className: String, resID: String?, accessibilityLabel: String?, text: String?, index: Int
    ) {
      self.className = className
      self.resID = resID
      self.accessibilityLabel = accessibilityLabel
      self.text = text
      self.index = index
    }

    package func encode(to encoder: any Encoder) throws {
      var container = encoder.container(keyedBy: CodingKeys.self)
      try container.encode(className, forKey: .className)
      // Every node field is required but nullable, so absent values are explicit nulls.
      try container.encodeNullable(resID, forKey: .resID)
      try container.encodeNullable(accessibilityLabel, forKey: .accessibilityLabel)
      try container.encodeNullable(text, forKey: .text)
      try container.encode(index, forKey: .index)
    }

    private enum CodingKeys: String, CodingKey {
      case className = "class"
      case resID = "res_id"
      case accessibilityLabel = "a11y_label"
      case text, index
    }
  }

  package struct Bounds: Encodable, Equatable, Sendable {
    package var x: Double
    package var y: Double
    package var w: Double
    package var h: Double

    package init(x: Double, y: Double, w: Double, h: Double) {
      self.x = x
      self.y = y
      self.w = w
      self.h = h
    }
  }

  package var selector: String
  package var nodes: [Node]
  package var pathID: String?
  package var x: Double
  package var y: Double
  package var bounds: Bounds
  package var interaction: Interaction

  package init(
    selector: String, nodes: [Node], pathID: String?, x: Double, y: Double, bounds: Bounds,
    interaction: Interaction
  ) {
    self.selector = selector
    self.nodes = nodes
    self.pathID = pathID
    self.x = x
    self.y = y
    self.bounds = bounds
    self.interaction = interaction
  }

  package func encode(to encoder: any Encoder) throws {
    var container = encoder.container(keyedBy: CodingKeys.self)
    try container.encode(selector, forKey: .selector)
    try container.encode(nodes, forKey: .nodes)
    try container.encodeNullable(pathID, forKey: .pathID)
    try container.encode(x, forKey: .x)
    try container.encode(y, forKey: .y)
    try container.encode(bounds, forKey: .bounds)
    try container.encode(interaction, forKey: .interaction)
  }

  private enum CodingKeys: String, CodingKey {
    case selector, nodes
    case pathID = "path_id"
    case x = "x_dp"
    case y = "y_dp"
    case bounds, interaction
  }
}

/// `network` of a `network_error` event, as `spec/schema/v1/event.json` defines it.
package struct WireNetwork: Encodable, Equatable, Sendable {
  package var method: String
  /// A path without query or fragment, with identifiers redacted.
  package var path: String
  package var status: Int
  package var durationMilliseconds: Double

  package init(method: String, path: String, status: Int, durationMilliseconds: Double) {
    self.method = method
    self.path = path
    self.status = status
    self.durationMilliseconds = durationMilliseconds
  }

  private enum CodingKeys: String, CodingKey {
    case method, path, status
    case durationMilliseconds = "duration_ms"
  }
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
