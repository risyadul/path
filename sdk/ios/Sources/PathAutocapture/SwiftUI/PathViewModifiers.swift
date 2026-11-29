#if canImport(SwiftUI) && canImport(UIKit)
  import SwiftUI

  extension View {
    /// Records a `screen` event named `name` each time this view appears. SwiftUI hosting
    /// controllers are not recorded as screens on their own, so use this on each screen's root
    /// view.
    public func pathScreen(_ name: String) -> some View {
      onAppear {
        ScreenObserver.shared.viewDidAppear(named: name)
      }
    }

    /// Sets the accessibility identifier that Path reports as `res_id` and in the selector.
    /// It reaches Path only where SwiftUI backs the view with a UIKit view (for example text
    /// fields, toggles and list cells).
    public func pathId(_ id: String) -> some View {
      accessibilityIdentifier(id)
    }

    /// Masks the view's text and accessibility label, optionally keeping an identifier, and
    /// paints over the view in session replay. Path reads the marker from the accessibility
    /// identifier, so it replaces any identifier set with `accessibilityIdentifier(_:)` on the
    /// same view; pass that identifier as `id`.
    public func pathMask(id: String? = nil) -> some View {
      accessibilityIdentifier(
        id.map { "\($0).\(PathMasking.identifierMarker)" } ?? PathMasking.identifierMarker
      )
      .background(PathMaskMarker())
    }
  }

  /// SwiftUI text and images have no UIKit view of their own, so replay finds the mask through
  /// a transparent view behind the content with the same frame, marked `pathMasked`.
  private struct PathMaskMarker: UIViewRepresentable {
    func makeUIView(context: Context) -> UIView {
      let view = UIView()
      view.isUserInteractionEnabled = false
      view.isAccessibilityElement = false
      view.backgroundColor = .clear
      view.pathMasked = true
      return view
    }

    func updateUIView(_ view: UIView, context: Context) {}
  }
#endif
