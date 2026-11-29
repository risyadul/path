import PathCore

/// A mask or unmask request for one view, from a local marker or a remote rule.
enum MaskMarker: Equatable, Sendable {
  case none, mask, unmask
}

/// One segment of an element selector, `Class:eq(index)#identifier`, as autocapture writes it.
struct SelectorSegment: Equatable, Sendable {
  var className: String
  var index: Int?
  var identifier: String?

  /// Whether a rule segment (where index and identifier are optional) matches a view segment.
  func matches(_ view: SelectorSegment) -> Bool {
    className == view.className
      && (index == nil || index == view.index)
      && (identifier == nil || identifier == view.identifier)
  }

  /// Parses `Class`, `Class:eq(2)`, `Class#id` or `Class:eq(2)#id`; nil when malformed.
  init?(parsing text: Substring) {
    var rest = text
    var identifier: String?
    if let hash = rest.firstIndex(of: "#") {
      identifier = String(rest[rest.index(after: hash)...])
      rest = rest[..<hash]
      if identifier?.isEmpty == true { return nil }
    }
    var index: Int?
    if let range = rest.range(of: ":eq(") {
      guard rest.hasSuffix(")"),
        let value = Int(rest[range.upperBound..<rest.index(before: rest.endIndex)]), value >= 0
      else { return nil }
      index = value
      rest = rest[..<range.lowerBound]
    }
    guard !rest.isEmpty else { return nil }
    self.init(className: String(rest), index: index, identifier: identifier)
  }

  init(className: String, index: Int?, identifier: String?) {
    self.className = className
    self.index = index
    self.identifier = identifier
  }
}

/// Remote masking rules prepared for matching during the hierarchy pass.
///
/// A rule matches a view when every criterion it names matches: `class` against the class or
/// any superclass (short or module-qualified name), `path_id` against the view's `pathId`, and
/// `selector` against the end of the view's selector path (the whole path when it starts with
/// `[root]`). On one view a matching mask rule beats a matching unmask rule.
struct MaskRuleSet: Equatable, Sendable {
  struct Rule: Equatable, Sendable {
    var action: MaskingRule.Action
    var className: String?
    var pathID: String?
    var selector: [SelectorSegment]?
    var isAnchored = false
  }

  static let rootSegment = "[root]"
  static let truncatedRootSegment = "…"

  let rules: [Rule]
  /// A mask rule with no criteria this SDK can apply: every view is masked.
  let masksEverything: Bool
  /// Mask-all fallbacks for `path.config.masking_rule_fallback`, including the ones the config
  /// reader already counted.
  let fallbackCount: Int
  let usesSelectors: Bool
  let usesPathIDs: Bool

  var isEmpty: Bool { rules.isEmpty && !masksEverything }

  static let empty = MaskRuleSet(config: RemoteConfig())

  init(config: RemoteConfig) {
    var compiled: [Rule] = []
    var masksEverything = false
    var extraFallbacks = 0
    for rule in config.maskingRules {
      if rule.matchesAll {
        masksEverything = true
        continue
      }
      var entry = Rule(action: rule.action, className: rule.className, pathID: rule.pathID)
      if let selector = rule.selector {
        if let parsed = Self.parse(selector: selector) {
          entry.selector = parsed.segments
          entry.isAnchored = parsed.isAnchored
        } else if rule.action == .unmask {
          continue  // an unmask rule must be fully understood
        } else if rule.className == nil, rule.pathID == nil {
          masksEverything = true  // a mask rule left without criteria masks everything
          extraFallbacks += 1
          continue
        }
      }
      compiled.append(entry)
    }
    rules = compiled
    self.masksEverything = masksEverything
    fallbackCount = config.maskingRuleFallbackCount + extraFallbacks
    usesSelectors = compiled.contains { $0.selector != nil }
    usesPathIDs = compiled.contains { $0.pathID != nil }
  }

  /// Indexes of rules whose `class` criterion is absent or matches one of `classNames`. Callers
  /// cache the result per class.
  func candidates(forClassNames classNames: [String]) -> [Int] {
    rules.indices.filter { index in
      guard let className = rules[index].className else { return true }
      return classNames.contains(className)
    }
  }

  /// The remote decision for a view, given the candidates for its class, its `pathId` and its
  /// selector path from the root's child down to the view.
  func decision(
    candidates: [Int], pathID: String?, path: ArraySlice<SelectorSegment>
  ) -> MaskMarker {
    var result = MaskMarker.none
    for index in candidates {
      let rule = rules[index]
      if let expected = rule.pathID, expected != pathID { continue }
      if let selector = rule.selector, !Self.matches(selector, anchored: rule.isAnchored, path) {
        continue
      }
      if rule.action == .mask { return .mask }
      result = .unmask
    }
    return result
  }

  static func matches(
    _ selector: [SelectorSegment], anchored: Bool, _ path: ArraySlice<SelectorSegment>
  ) -> Bool {
    guard selector.count <= path.count, !anchored || selector.count == path.count else {
      return false
    }
    for (rule, view) in zip(selector.reversed(), path.reversed()) where !rule.matches(view) {
      return false
    }
    return true
  }

  static func parse(selector: String) -> (segments: [SelectorSegment], isAnchored: Bool)? {
    var parts = selector.split(separator: ">", omittingEmptySubsequences: false)
    var isAnchored = false
    if parts.first == Substring(rootSegment) {
      isAnchored = true
      parts.removeFirst()
    } else if parts.first == Substring(truncatedRootSegment) {
      parts.removeFirst()
    }
    guard !parts.isEmpty else { return nil }
    var segments: [SelectorSegment] = []
    for part in parts {
      guard let segment = SelectorSegment(parsing: part) else { return nil }
      segments.append(segment)
    }
    return (segments, isAnchored)
  }
}

/// How one view is drawn in replay.
enum MaskResolution: Equatable, Sendable {
  /// Paint over the view and skip its subviews.
  case mask
  /// Show the view; its subviews inherit the unmask.
  case unmaskSubtree
  /// Show the view; its subviews decide for themselves.
  case show
}

/// The precedence rules, kept free of UIKit so they can be tested on any platform.
enum MaskPolicy {
  struct Inputs: Equatable, Sendable {
    /// Secure or password text entry: always masked.
    var isSecure = false
    /// An editable text input; an unmasked ancestor does not unmask it.
    var isTextInput = false
    /// Content no view property describes (web views, SwiftUI roots, video); an unmasked
    /// ancestor does not unmask it.
    var isOpaque = false
    /// Text, images and web content are masked unless something unmasks them.
    var isSensitiveByDefault = false
    var local = MaskMarker.none
    var remote = MaskMarker.none
    var inheritsUnmask = false
  }

  /// 1. Secure input → mask. 2. A mask marker or rule on the view itself → mask. 3. An unmask
  /// marker or rule on the view itself → unmask it and its subtree. 4. An unmasked ancestor →
  /// show, except text inputs and opaque content. 5. Otherwise sensitive views are masked by
  /// default.
  static func resolve(_ inputs: Inputs) -> MaskResolution {
    if inputs.isSecure { return .mask }
    if inputs.local == .mask || inputs.remote == .mask { return .mask }
    if inputs.local == .unmask || inputs.remote == .unmask { return .unmaskSubtree }
    if inputs.inheritsUnmask, !inputs.isTextInput, !inputs.isOpaque { return .unmaskSubtree }
    return inputs.isSensitiveByDefault ? .mask : .show
  }
}
