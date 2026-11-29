#if canImport(UIKit)
  import ObjectiveC
  import UIKit

  /// Replaces two UIKit methods with versions that run the original implementation first and
  /// then notify Path. Each is installed at most once per process.
  @MainActor
  enum Swizzler {
    private typealias SendEvent = @convention(c) (AnyObject, Selector, UIEvent) -> Void
    private typealias ViewDidAppear = @convention(c) (AnyObject, Selector, Bool) -> Void

    private static var installed: Set<String> = []

    /// Everyone who hears about `sendEvent(_:)`: autocapture's taps and replay's touch trail
    /// share the one hook.
    private static var sendEventHandlers: [@MainActor (UIEvent) -> Void] = []

    /// Adds `handler` to the `sendEvent(_:)` hook, installing the hook on first use.
    static func swizzleSendEvent(_ handler: @escaping @MainActor (UIEvent) -> Void) throws {
      try installSendEventHook()
      sendEventHandlers.append(handler)
    }

    private static func installSendEventHook() throws {
      let selector = #selector(UIApplication.sendEvent(_:))
      guard let method = try newlySwizzledMethod(UIApplication.self, selector) else { return }
      let original = unsafeBitCast(method_getImplementation(method), to: SendEvent.self)
      let replacement: @convention(block) (AnyObject, UIEvent) -> Void = { application, event in
        original(application, selector, event)
        MainActor.assumeIsolated {
          for handler in sendEventHandlers { handler(event) }
        }
      }
      method_setImplementation(method, imp_implementationWithBlock(replacement))
    }

    static func swizzleViewDidAppear(_ handler: @escaping @MainActor (UIViewController) -> Void)
      throws
    {
      let selector = #selector(UIViewController.viewDidAppear(_:))
      guard let method = try newlySwizzledMethod(UIViewController.self, selector) else { return }
      let original = unsafeBitCast(method_getImplementation(method), to: ViewDidAppear.self)
      let replacement: @convention(block) (AnyObject, Bool) -> Void = { controller, animated in
        original(controller, selector, animated)
        guard let controller = controller as? UIViewController else { return }
        MainActor.assumeIsolated { handler(controller) }
      }
      method_setImplementation(method, imp_implementationWithBlock(replacement))
    }

    /// Returns the method only the first time it is asked for, so nothing is swizzled twice.
    private static func newlySwizzledMethod(_ type: AnyClass, _ selector: Selector) throws
      -> Method?
    {
      let key = "\(type).\(NSStringFromSelector(selector))"
      guard let method = class_getInstanceMethod(type, selector) else {
        throw AutocaptureError.missingMethod(key)
      }
      return installed.insert(key).inserted ? method : nil
    }
  }
#endif

#if canImport(UIKit)
  import UIKit

  /// The touch stream autocapture observes, for other Path modules (session replay's touch
  /// trail). One `UIApplication.sendEvent(_:)` hook serves every observer.
  @MainActor
  package enum PathTouchEvents {
    /// Calls `handler` after UIKit delivered each event, on the main thread, for the rest of
    /// the process. Throws when the hook cannot be installed.
    package static func observe(_ handler: @escaping @MainActor (UIEvent) -> Void) throws {
      try Swizzler.swizzleSendEvent(handler)
    }
  }
#endif
