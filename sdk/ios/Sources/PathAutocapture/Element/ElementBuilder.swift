import Foundation
import PathCore

/// Turns a main-thread `TapCapture` into the wire element. Runs on the SDK queue.
enum ElementBuilder {
  static let maxNodes = 30
  static let maxTextNodes = 4
  static let maxSelectorLength = 255
  static let maxLabelLength = 64
  static let maxIndex = 10_000
  static let maxCoordinate = 100_000.0
  static let rootSegment = "[root]"
  /// Replaces the root segment when the selector had to drop its outermost ancestors.
  static let truncatedRootSegment = "…"

  static func element(from capture: TapCapture, interaction: WireElement.Interaction = .tap)
    -> WireElement
  {
    WireElement(
      selector: selector(for: capture),
      nodes: nodes(for: capture),
      pathID: capture.pathID.flatMap { nonEmpty(Truncation.string($0)) },
      x: coordinate(capture.x),
      y: coordinate(capture.y),
      bounds: WireElement.Bounds(
        x: coordinate(capture.frame.x),
        y: coordinate(capture.frame.y),
        w: max(0, coordinate(capture.frame.width)),
        h: max(0, coordinate(capture.frame.height))
      ),
      interaction: interaction
    )
  }

  static func nodes(for capture: TapCapture) -> [WireElement.Node] {
    capture.ancestry.prefix(maxNodes).enumerated().map { position, view in
      WireElement.Node(
        className: Truncation.string(view.className),
        resID: view.identifier.flatMap { nonEmpty(Truncation.string($0)) },
        accessibilityLabel: label(view.accessibilityLabel),
        text: position < maxTextNodes ? label(view.text) : nil,
        index: min(max(view.index, 0), maxIndex)
      )
    }
  }

  /// `[root]>Class:eq(i)#identifier>…` from the root down to the target. When the full path is
  /// longer than 255 characters, the outermost ancestors are dropped and the root segment
  /// becomes `…`, so the target end stays stable for heatmaps.
  static func selector(for capture: TapCapture) -> String {
    var views = capture.ancestry[...]
    if capture.reachesRoot, !views.isEmpty {
      views = views.dropLast()  // the root itself is `[root]`
    }
    if views.isEmpty {
      return rootSegment
    }
    var segments: [String] = []  // target first
    var length = 0
    var isTruncated = !capture.reachesRoot
    for view in views {
      let segment = self.segment(for: view)
      // One `>` separator per segment, plus the root segment.
      let needed = length + 1 + segment.unicodeScalars.count
      if needed + rootSegment.count > maxSelectorLength {
        isTruncated = true
        break
      }
      segments.append(segment)
      length = needed
    }
    if segments.isEmpty {
      // A single segment longer than the limit: keep its end.
      let segment = segment(for: views[views.startIndex])
      let tail = String(
        String.UnicodeScalarView(segment.unicodeScalars.suffix(maxSelectorLength - 2)))
      return truncatedRootSegment + ">" + tail
    }
    let root = isTruncated ? truncatedRootSegment : rootSegment
    return ([root] + segments.reversed()).joined(separator: ">")
  }

  private static func segment(for view: CapturedView) -> String {
    var segment = sanitized(view.className) + ":eq(\(min(max(view.index, 0), maxIndex)))"
    if let identifier = view.identifier, !identifier.isEmpty {
      segment += "#" + sanitized(Truncation.string(identifier))
    }
    return segment
  }

  /// Keeps the selector parseable: `>` separates segments and `#` starts an identifier.
  private static func sanitized(_ value: String) -> String {
    guard value.contains(where: { $0 == ">" || $0 == "#" || $0.isNewline }) else { return value }
    return String(value.map { $0 == ">" || $0 == "#" || $0.isNewline ? "_" : $0 })
  }

  private static func label(_ value: String?) -> String? {
    guard let value else { return nil }
    let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
    return nonEmpty(Truncation.string(trimmed, maxLength: maxLabelLength))
  }

  private static func nonEmpty(_ value: String) -> String? {
    value.isEmpty ? nil : value
  }

  /// Finite, within the schema range, rounded to 0.01 pt.
  static func coordinate(_ value: Double) -> Double {
    guard value.isFinite else { return 0 }
    let clamped = min(max(value, -maxCoordinate), maxCoordinate)
    return (clamped * 100).rounded() / 100
  }
}
