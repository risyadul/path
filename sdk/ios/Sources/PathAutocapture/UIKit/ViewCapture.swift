#if canImport(UIKit)
  import PathCore
  import UIKit

  /// Reads a tap's target and its ancestor chain. O(depth): it walks `superview` links only,
  /// never into subviews, and reads text from the target's first four nodes only.
  @MainActor
  enum ViewCapture {
    /// Ancestors beyond this depth are left out of the selector, which then starts with `…`.
    static let maxDepth = 128

    struct Result {
      let capture: TapCapture
      /// No interactive view was found in the chain.
      let isDead: Bool
    }

    /// - Parameters:
    ///   - hitView: The view UIKit delivered the touch to.
    ///   - windowPoint: Touch location in the coordinates of the hit view's window.
    ///   - interaction: Long presses are also attributed to views that handle long presses.
    static func capture(
      hitView: UIView, windowPoint: CGPoint, interaction: WireElement.Interaction = .tap
    ) -> Result {
      var chain: [UIView] = []
      chain.reserveCapacity(32)
      var current: UIView? = hitView
      while let view = current, chain.count < maxDepth {
        chain.append(view)
        current = view.superview
      }
      let reachesRoot = chain.last?.superview == nil

      let targetIndex = chain.firstIndex { isInteractive($0, for: interaction) }
      let target = targetIndex ?? 0
      let isDead =
        targetIndex == nil && !chain.contains { ClassInfo.entry(for: type(of: $0)).isHostingView }

      // Views at or below the outermost masked view are masked (a masked container hides
      // everything inside it). On a secure screen every node is.
      var identifiers: [String?] = []
      identifiers.reserveCapacity(chain.count)
      var outermostMasked = -1
      for (position, view) in chain.enumerated() {
        let parsed = PathMasking.parse(view.accessibilityIdentifier)
        identifiers.append(parsed.id)
        if parsed.isMasked || view.pathMasked || view is UITextInput {
          outermostMasked = position
        }
      }
      if let window = hitView.window, PathSecureScreen.isSecure(window) {
        outermostMasked = chain.count - 1
      }

      var ancestry: [CapturedView] = []
      ancestry.reserveCapacity(chain.count - target)
      var pathID: String?
      for position in target..<chain.count {
        let view = chain[position]
        let depth = position - target
        let isMasked = position <= outermostMasked
        let readsDetails = !isMasked && depth < ElementBuilder.maxNodes
        if pathID == nil, depth < ElementBuilder.maxNodes {
          pathID = view.pathId
        }
        ancestry.append(
          CapturedView(
            className: ClassInfo.entry(for: type(of: view)).name,
            identifier: identifiers[position],
            accessibilityLabel: readsDetails ? accessibilityLabel(of: view) : nil,
            text: readsDetails && depth < ElementBuilder.maxTextNodes ? text(of: view) : nil,
            index: siblingIndex(of: view)
          ))
      }

      let targetView = chain[target]
      let local = targetView.convert(windowPoint, from: nil)
      let frame = targetView.convert(targetView.bounds, to: nil)
      return Result(
        capture: TapCapture(
          ancestry: ancestry,
          reachesRoot: reachesRoot,
          pathID: pathID,
          x: Double(local.x),
          y: Double(local.y),
          frame: CapturedRect(
            x: Double(frame.origin.x), y: Double(frame.origin.y),
            width: Double(frame.width), height: Double(frame.height))
        ),
        isDead: isDead
      )
    }

    /// Enabled controls, cells, views with an enabled tap recognizer, and accessibility
    /// buttons receive taps; everything else passes them through. Long presses are also
    /// received by views with an enabled long-press recognizer or a context menu.
    static func isInteractive(
      _ view: UIView, for interaction: WireElement.Interaction = .tap
    ) -> Bool {
      if let control = view as? UIControl {
        return control.isEnabled
      }
      if view is UITableViewCell || view is UICollectionViewCell {
        return true
      }
      let isLongPress = interaction == .longPress
      if let recognizers = view.gestureRecognizers,
        recognizers.contains(where: {
          $0.isEnabled
            && ($0 is UITapGestureRecognizer || (isLongPress && $0 is UILongPressGestureRecognizer))
        })
      {
        return true
      }
      if isLongPress, view.interactions.contains(where: { $0 is UIContextMenuInteraction }) {
        return true
      }
      return view.isAccessibilityElement && view.accessibilityTraits.contains(.button)
    }

    /// Cells aggregate the labels of everything inside them, which would read the subtree and
    /// could include masked text, so their label is never read.
    private static func accessibilityLabel(of view: UIView) -> String? {
      guard view.isAccessibilityElement,
        !(view is UITableViewCell || view is UICollectionViewCell)
      else { return nil }
      return view.accessibilityLabel
    }

    /// Visible label text only: `UILabel` text and `UIButton` titles.
    private static func text(of view: UIView) -> String? {
      if let label = view as? UILabel {
        return label.text
      }
      if let button = view as? UIButton {
        return button.currentTitle
      }
      return nil
    }

    private static func siblingIndex(of view: UIView) -> Int {
      guard let superview = view.superview else { return 0 }
      return superview.subviews.firstIndex { $0 === view } ?? 0
    }
  }
#endif
