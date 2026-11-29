#if canImport(UIKit) && !os(watchOS)
  import PathAutocapture
  import PathCore
  import UIKit

  /// One O(n) pass over the window's views that collects the rectangles to paint over.
  ///
  /// Masked by default: labels with text, text fields and text views, image views with a
  /// non-symbol image, web views, and SwiftUI text and image content. Precedence is in
  /// `MaskPolicy`; a masked view's subviews are not visited, since its rectangle covers them.
  @MainActor
  final class HierarchyScanner {
    struct Result {
      /// Window coordinates, in points.
      var masks: [CGRect]
      var visitedViews: Int
      /// The deadline passed before the pass finished; the masks are incomplete.
      var isAborted: Bool
    }

    private static let deadlineCheckInterval = 32
    private static let secureContentTypes: Set<UITextContentType> = [
      .password, .newPassword, .oneTimeCode,
    ]

    let traits = ClassTraitsCache()
    private let nowNanoseconds: () -> UInt64

    // Per-pass state, kept in properties so the recursion passes few arguments.
    private var window: UIWindow?
    private var masks: [CGRect] = []
    private var swiftUIContent: [CGRect] = []
    private var unmaskRegions: [CGRect] = []
    private var path: [SelectorSegment] = []
    private var visited = 0
    private var deadline: UInt64 = .max
    private var isAborted = false

    init(nowNanoseconds: @escaping () -> UInt64) {
      self.nowNanoseconds = nowNanoseconds
    }

    func scan(_ window: UIWindow, deadline: UInt64 = .max) -> Result {
      let rules = traits.rules
      if rules.masksEverything {
        return Result(masks: [window.bounds], visitedViews: 0, isAborted: false)
      }
      self.window = window
      self.deadline = deadline
      masks.removeAll(keepingCapacity: true)
      swiftUIContent.removeAll(keepingCapacity: true)
      unmaskRegions.removeAll(keepingCapacity: true)
      path.removeAll(keepingCapacity: true)
      visited = 0
      isAborted = false
      visitChildren(of: window, clip: window.bounds, inheritsUnmask: false, rules: rules)
      for rect in swiftUIContent where !unmaskRegions.contains(where: { $0.contains(rect) }) {
        masks.append(rect)
      }
      self.window = nil
      return Result(masks: masks, visitedViews: visited, isAborted: isAborted)
    }

    private func visitChildren(
      of view: UIView, clip: CGRect, inheritsUnmask: Bool, rules: MaskRuleSet
    ) {
      for (index, subview) in view.subviews.enumerated() {
        if isAborted { return }
        visit(subview, index: index, clip: clip, inheritsUnmask: inheritsUnmask, rules: rules)
      }
    }

    private func visit(
      _ view: UIView, index: Int, clip: CGRect, inheritsUnmask: Bool, rules: MaskRuleSet
    ) {
      guard !view.isHidden, view.alpha > 0.01, let window else { return }
      visited += 1
      if visited % Self.deadlineCheckInterval == 0, nowNanoseconds() > deadline {
        isAborted = true
        return
      }
      let traits = traits.traits(for: view)
      let usesPath = rules.usesSelectors
      if usesPath {
        path.append(
          SelectorSegment(
            className: traits.shortName, index: index,
            identifier: ReplayMarkers.reportedIdentifier(view.accessibilityIdentifier)))
      }
      defer { if usesPath { path.removeLast() } }

      var inputs = MaskPolicy.Inputs()
      inputs.local = Self.marker(ReplayMarkers.marker(of: view))
      if !rules.rules.isEmpty, !traits.candidates.isEmpty {
        inputs.remote = rules.decision(
          candidates: traits.candidates, pathID: rules.usesPathIDs ? view.pathId : nil,
          path: path[...])
      }
      inputs.inheritsUnmask = inheritsUnmask
      classify(view, traits.kind, into: &inputs)

      let resolution = MaskPolicy.resolve(inputs)
      if resolution == .mask {
        let rect = view.convert(view.bounds, to: window).intersection(clip)
        if !rect.isNull, !rect.isEmpty { masks.append(rect) }
        return
      }
      if inputs.local == .unmask || inputs.remote == .unmask {
        unmaskRegions.append(view.convert(view.bounds, to: window))
      }
      let isUnmasked = resolution == .unmaskSubtree
      var childClip = clip
      if view.clipsToBounds {
        childClip = clip.intersection(view.convert(view.bounds, to: window))
        if childClip.isNull || childClip.isEmpty { return }
      }
      if traits.isSwiftUI, !isUnmasked {
        collectContentLayers(of: view.layer, in: window, clip: childClip)
      }
      visitChildren(of: view, clip: childClip, inheritsUnmask: isUnmasked, rules: rules)
    }

    private func classify(
      _ view: UIView, _ kind: ClassTraits.Kind, into inputs: inout MaskPolicy.Inputs
    ) {
      switch kind {
      case .label:
        let label = unsafeDowncast(view, to: UILabel.self)
        inputs.isSensitiveByDefault = (label.attributedText?.length ?? 0) > 0
      case .textField:
        let field = unsafeDowncast(view, to: UITextField.self)
        inputs.isSecure =
          field.isSecureTextEntry
          || field.textContentType.map(Self.secureContentTypes.contains) == true
        inputs.isTextInput = true
        inputs.isSensitiveByDefault = true
      case .textView:
        let textView = unsafeDowncast(view, to: UITextView.self)
        inputs.isSecure =
          textView.isSecureTextEntry
          || textView.textContentType.map(Self.secureContentTypes.contains) == true
        inputs.isTextInput = textView.isEditable
        inputs.isSensitiveByDefault = true
      case .imageView:
        let image = unsafeDowncast(view, to: UIImageView.self).image
        inputs.isSensitiveByDefault = image.map { !$0.isSymbolImage } ?? false
      case .webView, .swiftUIDrawing:
        inputs.isSensitiveByDefault = true
      case .other:
        break
      }
    }

    /// SwiftUI draws text and images into layers that have no view; any such layer with
    /// contents is masked unless it lies inside an unmasked region.
    private func collectContentLayers(of layer: CALayer, in window: UIWindow, clip: CGRect) {
      guard let sublayers = layer.sublayers else { return }
      for sublayer in sublayers where !(sublayer.delegate is UIView) {
        guard !sublayer.isHidden, sublayer.opacity > 0.01 else { continue }
        if sublayer.contents != nil {
          let rect = sublayer.convert(sublayer.bounds, to: window.layer).intersection(clip)
          if !rect.isNull, !rect.isEmpty { swiftUIContent.append(rect) }
        } else {
          collectContentLayers(of: sublayer, in: window, clip: clip)
        }
      }
    }

    private static func marker(_ marker: ReplayMarkers.Marker) -> MaskMarker {
      switch marker {
      case .none: return .none
      case .mask: return .mask
      case .unmask: return .unmask
      }
    }
  }
#endif
