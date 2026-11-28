#if canImport(UIKit)
  import PathCore
  import UIKit

  /// Records a `screen` event when a content view controller appears.
  ///
  /// Skipped: navigation, tab bar, page and split view containers; controllers defined by the
  /// OS (alerts, system pickers, SwiftUI hosting controllers); and children embedded in any
  /// other container, which are parts of their parent's screen. `PathScreenNameProviding`
  /// overrides all of these rules.
  @MainActor
  final class ScreenObserver {
    static let shared = ScreenObserver()
    static let maxCallNanoseconds: UInt64 = 500_000

    var environment: CaptureEnvironment
    var isEnabled = false
    private weak var lastController: UIViewController?

    init(environment: CaptureEnvironment = .live) {
      self.environment = environment
    }

    func controllerDidAppear(_ controller: UIViewController) {
      guard isEnabled, !environment.isTripped() else { return }
      // Screens are cheap (no tree walk) and define the context of every later event, so they
      // are measured but never skipped.
      let name = environment.budget.measure(maxCallNanoseconds: Self.maxCallNanoseconds) {
        Self.screenName(for: controller)
      }.value
      // A controller that reappears without another screen in between is the same view.
      guard let name, controller !== lastController else { return }
      lastController = controller
      environment.submit(.screen(name, properties: [:]))
    }

    /// From SwiftUI's `.pathScreen(_:)`.
    func viewDidAppear(named name: String) {
      guard !environment.isTripped(), !name.isEmpty else { return }
      lastController = nil
      environment.submit(.screen(name, properties: [:]))
    }

    static func screenName(for controller: UIViewController) -> String? {
      if let provider = controller as? any PathScreenNameProviding {
        return provider.pathScreenName.flatMap { $0.isEmpty ? nil : $0 }
      }
      if isStandardContainer(controller) {
        return nil
      }
      if let parent = controller.parent, !isStandardContainer(parent) {
        return nil
      }
      let type: AnyClass = Swift.type(of: controller)
      if ClassInfo.isSystem(type) {
        return nil
      }
      return ClassInfo.entry(for: type).name
    }

    static func isStandardContainer(_ controller: UIViewController) -> Bool {
      controller is UINavigationController || controller is UITabBarController
        || controller is UIPageViewController || controller is UISplitViewController
    }
  }
#endif
