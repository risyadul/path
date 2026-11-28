#if canImport(UIKit)
  import PathCore
  import Testing
  import UIKit

  @testable import PathAutocapture

  final class CheckoutViewController: UIViewController {}
  final class GenericViewController<Model>: UIViewController {}

  final class NamedViewController: UIViewController, PathScreenNameProviding {
    var pathScreenName: String? = "Order Detail"
  }

  final class HiddenViewController: UIViewController, PathScreenNameProviding {
    var pathScreenName: String? { nil }
  }

  final class ContainerViewController: UIViewController {}

  @MainActor
  struct ScreenObserverTests {
    let environment = TestEnvironment()
    let observer: ScreenObserver

    init() {
      observer = ScreenObserver(environment: environment.make())
      observer.isEnabled = true
    }

    @Test func contentControllersAreNamedAfterTheirClass() {
      observer.controllerDidAppear(CheckoutViewController())
      observer.controllerDidAppear(GenericViewController<Int>())
      #expect(
        environment.recorder.screenNames == ["CheckoutViewController", "GenericViewController"])
    }

    @Test func containersSystemControllersAndEmbeddedChildrenAreSkipped() {
      let content = CheckoutViewController()
      let navigation = UINavigationController(rootViewController: content)
      let tabs = UITabBarController()
      let container = ContainerViewController()
      let child = CheckoutViewController()
      container.addChild(child)
      let alert = UIAlertController(title: "t", message: nil, preferredStyle: .alert)

      for controller in [navigation, tabs, UIPageViewController(), child, alert] {
        observer.controllerDidAppear(controller)
      }
      #expect(environment.recorder.screenNames.isEmpty)

      observer.controllerDidAppear(content)  // a navigation child is a screen
      observer.controllerDidAppear(container)
      #expect(
        environment.recorder.screenNames == ["CheckoutViewController", "ContainerViewController"])
    }

    @Test func providedNamesWinAndNilHidesTheController() {
      let named = NamedViewController()
      let container = ContainerViewController()
      container.addChild(named)
      observer.controllerDidAppear(named)
      observer.controllerDidAppear(HiddenViewController())
      #expect(environment.recorder.screenNames == ["Order Detail"])
    }

    @Test func theSameControllerAppearingTwiceInARowIsOneScreen() {
      let first = CheckoutViewController()
      let second = NamedViewController()
      observer.controllerDidAppear(first)
      observer.controllerDidAppear(first)
      observer.controllerDidAppear(second)
      observer.controllerDidAppear(first)
      #expect(
        environment.recorder.screenNames
          == ["CheckoutViewController", "Order Detail", "CheckoutViewController"])
    }

    @Test func swiftUIScreensAndTheKillSwitch() {
      observer.viewDidAppear(named: "Home")
      observer.viewDidAppear(named: "")
      environment.isTripped = true
      observer.viewDidAppear(named: "Ignored")
      observer.controllerDidAppear(CheckoutViewController())
      #expect(environment.recorder.screenNames == ["Home"])
    }
  }

  /// Installs the real swizzles once for the whole test process.
  @MainActor
  struct InstallTests {
    @Test func installHooksViewDidAppearOnceAndCallsUIKitFirst() {
      let environment = TestEnvironment()
      let taps = TapObserver(environment: environment.make())
      let screens = ScreenObserver(environment: environment.make())

      PathAutocapture.install(PathAutocaptureOptions(), taps: taps, screens: screens)
      PathAutocapture.install(PathAutocaptureOptions(), taps: taps, screens: screens)
      CheckoutViewController().viewDidAppear(false)

      #expect(taps.isEnabled && screens.isEnabled)
      #expect(environment.recorder.screenNames == ["CheckoutViewController"])
      #expect(environment.tripErrors.isEmpty)
    }
  }
#endif
