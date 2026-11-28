#if canImport(UIKit)
  import PathCore
  import UIKit

  /// What `PathAutocapture.install(_:)` records.
  public struct PathAutocaptureOptions: Sendable {
    /// Taps and long presses on UIKit views, as `$tap` and `$long_press` events (type
    /// `autocapture`) with an element and `$rage_tap`/`$dead_tap` properties.
    public var capturesTaps: Bool
    /// `screen` events when content view controllers appear.
    public var capturesScreens: Bool

    public init(capturesTaps: Bool = true, capturesScreens: Bool = true) {
      self.capturesTaps = capturesTaps
      self.capturesScreens = capturesScreens
    }
  }

  /// Automatic capture of taps and screens.
  ///
  /// Call `install(_:)` once on the main thread after `Path.setup`. Events are recorded only
  /// while the user is opted in, like every other Path event. For failed HTTP requests, attach
  /// `PathURLSessionMetrics` to your sessions.
  @MainActor
  public enum PathAutocapture {
    private static var isInstalled = false

    /// Hooks `UIApplication.sendEvent(_:)` and `UIViewController.viewDidAppear(_:)`. Both hooks
    /// run UIKit's implementation first. Later calls do nothing; options apply from the first.
    public static func install(_ options: PathAutocaptureOptions = PathAutocaptureOptions()) {
      install(options, taps: .shared, screens: .shared)
    }

    static func install(
      _ options: PathAutocaptureOptions, taps: TapObserver, screens: ScreenObserver
    ) {
      guard !isInstalled, !PathKillSwitch.isTripped else { return }
      isInstalled = true
      taps.isEnabled = options.capturesTaps
      screens.isEnabled = options.capturesScreens
      do {
        if options.capturesTaps {
          try Swizzler.swizzleSendEvent { taps.observe($0) }
        }
        if options.capturesScreens {
          try Swizzler.swizzleViewDidAppear { screens.controllerDidAppear($0) }
        }
      } catch {
        taps.isEnabled = false
        screens.isEnabled = false
        taps.environment.trip(error)
      }
    }
  }
#endif
