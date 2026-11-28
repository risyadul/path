/// Applies the event schema's string and property limits. Limits count Unicode code points.
package enum Truncation {
  package static let maxStringLength = 255
  package static let maxPropertyCount = 254

  package static func string(_ value: String, maxLength: Int = maxStringLength) -> String {
    let scalars = value.unicodeScalars
    guard scalars.count > maxLength else { return value }
    var view = String.UnicodeScalarView()
    view.append(contentsOf: scalars.prefix(maxLength))
    return String(view)
  }

  /// Truncates names and values, drops empty names and keeps at most 254 entries.
  ///
  /// Entries are taken in name order so the kept set is deterministic; when two names collide
  /// after truncation the first in that order wins.
  package static func properties(_ properties: [String: String]) -> [String: String] {
    var result: [String: String] = [:]
    result.reserveCapacity(min(properties.count, maxPropertyCount))
    for name in properties.keys.sorted() {
      guard result.count < maxPropertyCount else { break }
      let truncatedName = string(name)
      guard !truncatedName.isEmpty, result[truncatedName] == nil, let value = properties[name]
      else { continue }
      result[truncatedName] = string(value)
    }
    return result
  }

  /// The properties of one event: its own `properties` first, then `superProperties` in name
  /// order in the room left under the cap. Event properties win on a name clash and are never
  /// crowded out. `superProperties` must already be truncated.
  package static func eventProperties(
    _ properties: [String: String], superProperties: [String: String]
  ) -> [String: String] {
    var result = self.properties(properties)
    guard !superProperties.isEmpty else { return result }
    var room = maxPropertyCount - result.count
    for name in superProperties.keys.sorted() {
      guard room > 0 else { break }
      guard result[name] == nil, let value = superProperties[name] else { continue }
      result[name] = value
      room -= 1
    }
    return result
  }
}
