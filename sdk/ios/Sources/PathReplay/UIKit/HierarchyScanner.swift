#if canImport(UIKit) && !os(watchOS)
  import PathAutocapture
  import PathCore
  import UIKit

  /// One O(n) pass over the window's views that collects the rectangles to paint over.
  ///
  /// Masked by default: labels with text, text fields and text views, image views with a
  /// non-symbol image, `CATextLayer` text, app views that override `draw(_:)`, web views, video,
  /// and SwiftUI hosting views (whole). Precedence is in `MaskPolicy`; a masked view's subviews
  /// are not visited, since its rectangle covers them: a masked container paints its whole
  /// bounds.
  ///
  /// Web views, video and SwiftUI roots draw content no view property describes, so only an
  /// unmask on that view itself reveals them, never one inherited from a container. A SwiftUI
  /// root counts as unmasked itself when it is `pathUnmasked`, matches an unmask rule, or its
  /// root view uses `.pathReplayUnmask()`; SwiftUI content inside it is then shown, except
  /// secure fields, text inputs and `.pathMask()` views. Until a test with a host app proves
  /// per-layer masking of SwiftUI content, nothing finer is attempted.
  ///
  /// The frame is drawn from the presentation state (`drawHierarchy(afterScreenUpdates: false)`),
  /// so the pass stops as soon as the window or a visited view has a running animation: during
  /// a push, a sheet or a keyboard transition, model frames would put masks where content is
  /// going, not where it is drawn. Rectangles come from presentation layers when they exist.
  @MainActor
  final class HierarchyScanner {
    struct Result {
      /// Window coordinates, in points.
      var masks: [CGRect]
      var visitedViews: Int
      /// The deadline passed before the pass finished; the masks are incomplete.
      var isAborted: Bool
      /// The window or a visited view is animating; the masks are incomplete and must not be
      /// used.
      var isAnimating = false
    }

    private static let deadlineCheckInterval = 32
    private static let secureContentTypes: Set<UITextContentType> = [
      .password, .newPassword, .oneTimeCode,
    ]
    /// How far below a SwiftUI root its `.pathReplayUnmask()` marker is looked for.
    private static let rootMarkerSearchLimit = 64
    /// How deep layers without a view of their own are searched for video.
    private static let maxLayerDepth = 3
    private static let videoLayerClasses: [AnyClass] = [
      "AVPlayerLayer", "AVSampleBufferDisplayLayer",
    ]
    .compactMap(NSClassFromString)

    let traits = ClassTraitsCache()
    private let nowNanoseconds: () -> UInt64

    // Per-pass state, kept in properties so the recursion passes few arguments.
    private var window: UIWindow?
    private var windowPresentation: CALayer?
    private var masks: [CGRect] = []
    private var path: [SelectorSegment] = []
    /// Greater than zero inside an unmasked SwiftUI root, whose SwiftUI views are its content.
    private var swiftUIRootDepth = 0
    private var visited = 0
    private var deadline: UInt64 = .max
    private var isAborted = false
    private var isAnimating = false
    private var isStopped: Bool { isAborted || isAnimating }

    init(nowNanoseconds: @escaping () -> UInt64) {
      self.nowNanoseconds = nowNanoseconds
    }

    func scan(_ window: UIWindow, deadline: UInt64 = .max) -> Result {
      let rules = traits.rules
      if rules.masksEverything {
        return Result(masks: [window.bounds], visitedViews: 0, isAborted: false)
      }
      if window.layer.animationKeys() != nil {
        return Result(masks: [], visitedViews: 0, isAborted: false, isAnimating: true)
      }
      self.window = window
      windowPresentation = window.layer.presentation()
      self.deadline = deadline
      masks.removeAll(keepingCapacity: true)
      path.removeAll(keepingCapacity: true)
      swiftUIRootDepth = 0
      visited = 0
      isAborted = false
      isAnimating = false
      visitChildren(of: window, clip: window.bounds, inheritsUnmask: false, rules: rules)
      self.window = nil
      windowPresentation = nil
      return Result(
        masks: masks, visitedViews: visited, isAborted: isAborted, isAnimating: isAnimating)
    }

    private func visitChildren(
      of view: UIView, clip: CGRect, inheritsUnmask: Bool, rules: MaskRuleSet
    ) {
      for (index, subview) in view.subviews.enumerated() {
        if isStopped { return }
        visit(subview, index: index, clip: clip, inheritsUnmask: inheritsUnmask, rules: rules)
      }
    }

    private func visit(
      _ view: UIView, index: Int, clip: CGRect, inheritsUnmask: Bool, rules: MaskRuleSet
    ) {
      guard !view.isHidden, let window else { return }
      // Before the alpha check: a view fading out has a model alpha of 0 but is still drawn.
      if view.layer.animationKeys() != nil {
        isAnimating = true
        return
      }
      guard view.alpha > 0.01 else { return }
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
      let opensSwiftUIRoot = traits.isSwiftUI && swiftUIRootDepth == 0
      if opensSwiftUIRoot {
        inputs.isOpaque = true
        inputs.isSensitiveByDefault = true
        if inputs.local == .none, inputs.remote == .none, hasRootUnmaskMarker(view, in: window) {
          inputs.local = .unmask
        }
      }

      let resolution = MaskPolicy.resolve(inputs)
      if resolution == .mask {
        let rect = windowRect(of: view.layer, in: window).intersection(clip)
        if !rect.isNull, !rect.isEmpty { masks.append(rect) }
        return
      }
      let isUnmasked = resolution == .unmaskSubtree
      var childClip = clip
      if view.clipsToBounds {
        childClip = clip.intersection(windowRect(of: view.layer, in: window))
        if childClip.isNull || childClip.isEmpty { return }
      }
      if let sublayers = view.layer.sublayers, sublayers.count > view.subviews.count {
        let isUnmaskedItself = inputs.local == .unmask || inputs.remote == .unmask
        scanLayers(
          sublayers, depth: 0, revealsOpaque: isUnmaskedItself, revealsText: isUnmasked,
          clip: childClip)
      }
      if opensSwiftUIRoot { swiftUIRootDepth += 1 }
      visitChildren(of: view, clip: childClip, inheritsUnmask: isUnmasked, rules: rules)
      if opensSwiftUIRoot { swiftUIRootDepth -= 1 }
    }

    /// Layers without a view of their own: an `AVPlayerLayer` or a `CATextLayer` added to a
    /// plain view. Video is shown only when the view is unmasked itself; text also when the
    /// unmask is inherited, as for labels.
    private func scanLayers(
      _ layers: [CALayer], depth: Int, revealsOpaque: Bool, revealsText: Bool, clip: CGRect
    ) {
      guard let window else { return }
      for layer in layers where !(layer.delegate is UIView) {
        if isStopped { return }
        guard !layer.isHidden, layer.opacity > 0.01 else { continue }
        let isMasked: Bool
        if Self.videoLayerClasses.contains(where: { layer.isKind(of: $0) }) {
          isMasked = !revealsOpaque
        } else if let text = layer as? CATextLayer {
          isMasked = !revealsText && text.string != nil
        } else {
          if depth < Self.maxLayerDepth, let sublayers = layer.sublayers {
            scanLayers(
              sublayers, depth: depth + 1, revealsOpaque: revealsOpaque, revealsText: revealsText,
              clip: clip)
          }
          continue
        }
        guard isMasked else { continue }
        if layer.animationKeys() != nil {
          isAnimating = true
          return
        }
        let rect = windowRect(of: layer, in: window).intersection(clip)
        if !rect.isNull, !rect.isEmpty { masks.append(rect) }
      }
    }

    /// Whether `root` holds a `.pathReplayUnmask()` marker that covers its safe area, which is
    /// how the modifier on a SwiftUI root view shows up in UIKit.
    private func hasRootUnmaskMarker(_ root: UIView, in window: UIWindow) -> Bool {
      let target = root.convert(root.bounds.inset(by: root.safeAreaInsets), to: window)
        .insetBy(dx: 1, dy: 1)
      guard !target.isNull, !target.isEmpty else { return false }
      var queue: [UIView] = root.subviews
      var next = 0
      while next < queue.count, next < Self.rootMarkerSearchLimit {
        let view = queue[next]
        next += 1
        if view is ReplayUnmaskMarkerView, !view.isHidden,
          view.convert(view.bounds, to: window).contains(target)
        {
          return true
        }
        queue.append(contentsOf: view.subviews)
      }
      return false
    }

    /// The layer's rectangle as the frame shows it: from the presentation layers when the
    /// render server has them, otherwise from the model.
    private func windowRect(of layer: CALayer, in window: UIWindow) -> CGRect {
      if let windowPresentation, let presentation = layer.presentation() {
        return presentation.convert(presentation.bounds, to: windowPresentation)
      }
      return layer.convert(layer.bounds, to: window.layer)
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
      case .webView, .video:
        inputs.isOpaque = true
        inputs.isSensitiveByDefault = true
      case .swiftUISecure:
        inputs.isSecure = true
      case .swiftUIDrawing, .customDrawn:
        inputs.isSensitiveByDefault = true
      case .textLayer:
        inputs.isSensitiveByDefault = unsafeDowncast(view.layer, to: CATextLayer.self).string != nil
      case .other:
        break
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
