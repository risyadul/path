#if canImport(UIKit) && !os(watchOS)
  import ObjectiveC
  import PathAutocapture
  import UIKit

  /// Replay reads autocapture's markers (`pathMasked`, `pathId`, the `path-mask` identifier) and
  /// adds one of its own, `pathUnmasked`, so one marker means the same thing to both modules.
  enum ReplayMarkers {
    /// `accessibilityIdentifier` value, or suffix after a `.`, that unmasks a view in replay.
    static let unmaskIdentifier = "path-unmask"

    enum Marker: Equatable, Sendable {
      case none, mask, unmask
    }

    nonisolated(unsafe) fileprivate static let unmaskedKey = UnsafeRawPointer(
      UnsafeMutableRawPointer.allocate(byteCount: 1, alignment: 1))

    /// The marker set on `view` itself. Masking wins when both are set.
    @MainActor
    static func marker(of view: UIView) -> Marker {
      if view.pathMasked { return .mask }
      let identifier = marker(inIdentifier: view.accessibilityIdentifier)
      if identifier == .mask { return .mask }
      if objc_getAssociatedObject(view, unmaskedKey) != nil { return .unmask }
      return identifier
    }

    static func marker(inIdentifier identifier: String?) -> Marker {
      if PathMasking.parse(identifier).isMasked { return .mask }
      guard let identifier else { return .none }
      if identifier == unmaskIdentifier || identifier.hasSuffix("." + unmaskIdentifier) {
        return .unmask
      }
      return .none
    }

    /// The identifier as selectors report it: without a mask or unmask marker suffix.
    static func reportedIdentifier(_ raw: String?) -> String? {
      let parsed = PathMasking.parse(raw)
      guard !parsed.isMasked, let raw else { return parsed.id }
      if raw == unmaskIdentifier { return nil }
      if raw.hasSuffix("." + unmaskIdentifier) {
        return String(raw.dropLast(unmaskIdentifier.count + 1))
      }
      return raw
    }
  }

  extension UIView {
    /// When true, replay shows this view and its subviews unmasked, except secure text fields,
    /// which are always masked, and descendants marked `pathMasked`. Text inputs inside it stay
    /// masked unless they are unmasked directly. `pathMasked` on the same view wins.
    public var pathUnmasked: Bool {
      get { objc_getAssociatedObject(self, ReplayMarkers.unmaskedKey) != nil }
      set {
        objc_setAssociatedObject(
          self, ReplayMarkers.unmaskedKey, newValue ? true : nil,
          .OBJC_ASSOCIATION_RETAIN_NONATOMIC)
      }
    }
  }
#endif

#if canImport(SwiftUI) && canImport(UIKit) && !os(watchOS)
  import SwiftUI

  extension View {
    /// Shows this view's text and images in session replay. Secure fields stay masked, and
    /// `pathMask()` inside it still masks.
    public func pathReplayUnmask() -> some View {
      background(PathUnmaskMarker())
    }
  }

  /// SwiftUI text and images have no UIKit view of their own, so the marker is a transparent
  /// view behind the content with the same frame; replay treats its rectangle as unmasked.
  private struct PathUnmaskMarker: UIViewRepresentable {
    func makeUIView(context: Context) -> UIView {
      let view = UIView()
      view.isUserInteractionEnabled = false
      view.isAccessibilityElement = false
      view.backgroundColor = .clear
      view.pathUnmasked = true
      return view
    }

    func updateUIView(_ view: UIView, context: Context) {}
  }
#endif
