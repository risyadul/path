#if canImport(UIKit)
  import PathCore
  import UIKit

  /// Secure-screen and masked-view checks shared by autocapture and replay, so one marker means
  /// the same thing to both modules.
  package enum PathSecureScreen {
    private static let maxDepth = 16

    /// A screen the app marked secure: the window, or the view of the visible view controller
    /// (following presentations, navigation and tab bar controllers), is `pathMasked`.
    @MainActor
    package static func isSecure(_ window: UIWindow) -> Bool {
      if window.pathMasked { return true }
      var controller = window.rootViewController
      var depth = 0
      while let current = controller, depth < maxDepth {
        depth += 1
        if current.viewIfLoaded?.pathMasked == true { return true }
        if let presented = current.presentedViewController, !presented.isBeingDismissed {
          controller = presented
        } else if let navigation = current as? UINavigationController {
          controller = navigation.topViewController
        } else if let tabs = current as? UITabBarController {
          controller = tabs.selectedViewController
        } else {
          controller = nil
        }
      }
      return false
    }

    /// Whether `view` or an ancestor is masked: `pathMasked`, the `path-mask` identifier, or
    /// secure text entry. O(depth).
    @MainActor
    package static func isInsideMaskedView(_ view: UIView?) -> Bool {
      var current = view
      while let view = current {
        if view.pathMasked || PathMasking.parse(view.accessibilityIdentifier).isMasked {
          return true
        }
        if let field = view as? UITextField, field.isSecureTextEntry { return true }
        if let textView = view as? UITextView, textView.isSecureTextEntry { return true }
        current = view.superview
      }
      return false
    }
  }
#endif
