/// What the main thread records about one view in a tap's ancestor chain. Strings are copied
/// as-is; trimming, truncation and selector building happen later, off the main thread.
struct CapturedView: Sendable, Equatable {
  var className: String
  /// `accessibilityIdentifier`, with the `.pathMask()` marker already removed.
  var identifier: String?
  /// Nil for masked views, text inputs, cells (whose label aggregates their subviews) and nodes
  /// past the node limit.
  var accessibilityLabel: String?
  /// Only for the first four nodes, from `UILabel` or `UIButton` titles; nil when masked.
  var text: String?
  /// Position among the superview's subviews.
  var index: Int
}

/// A rectangle in points.
struct CapturedRect: Sendable, Equatable {
  var x: Double
  var y: Double
  var width: Double
  var height: Double
}

/// An immutable snapshot of one tap, taken on the main thread in O(depth).
struct TapCapture: Sendable, Equatable {
  /// The attributed target first, then its ancestors, ending with the root view when
  /// `reachesRoot` is true.
  var ancestry: [CapturedView]
  var reachesRoot: Bool
  var pathID: String?
  /// Tap position in points relative to the target.
  var x: Double
  var y: Double
  /// Target frame in window coordinates, in points.
  var frame: CapturedRect
}

/// Marks views whose text and accessibility label must never be captured.
public enum PathMasking {
  /// `accessibilityIdentifier` value, or suffix after a `.`, that masks a view. SwiftUI's
  /// `.pathMask()` sets it.
  public static let identifierMarker = "path-mask"

  /// Splits an identifier into the reported ID and whether it carries the mask marker.
  package static func parse(_ identifier: String?) -> (id: String?, isMasked: Bool) {
    guard let identifier, !identifier.isEmpty else { return (nil, false) }
    if identifier == identifierMarker { return (nil, true) }
    let suffix = "." + identifierMarker
    guard identifier.hasSuffix(suffix) else { return (identifier, false) }
    let id = String(identifier.dropLast(suffix.count))
    return (id.isEmpty ? nil : id, true)
  }
}
