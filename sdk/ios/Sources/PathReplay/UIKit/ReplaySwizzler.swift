#if canImport(UIKit) && !os(watchOS)
  import ObjectiveC
  import UIKit

  struct ReplaySwizzleError: Error {
    var method: String
  }

  /// Replaces `UIView.layoutSubviews` with a version that runs the original implementation first
  /// and then marks the screen dirty. Chains with any other hook on the same method (the previous
  /// implementation is called, whatever it is) and is installed at most once per process.
  /// Touches come from autocapture's `sendEvent(_:)` hook.
  @MainActor
  enum ReplaySwizzler {
    private typealias LayoutSubviews = @convention(c) (AnyObject, Selector) -> Void

    private static var installed: Set<String> = []

    /// The hook only sets a flag: layout is hot, so it does no other work.
    static func hookLayoutSubviews() throws {
      let selector = #selector(UIView.layoutSubviews)
      guard let method = try newMethod(UIView.self, selector) else { return }
      let original = unsafeBitCast(method_getImplementation(method), to: LayoutSubviews.self)
      let replacement: @convention(block) (AnyObject) -> Void = { view in
        original(view, selector)
        ReplayDirtyFlag.isSet = true
      }
      method_setImplementation(method, imp_implementationWithBlock(replacement))
    }

    private static func newMethod(_ type: AnyClass, _ selector: Selector) throws -> Method? {
      let key = "\(type).\(NSStringFromSelector(selector))"
      guard let method = class_getInstanceMethod(type, selector) else {
        throw ReplaySwizzleError(method: key)
      }
      return installed.insert(key).inserted ? method : nil
    }
  }
#endif
