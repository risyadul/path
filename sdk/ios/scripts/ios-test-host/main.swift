// A minimal UIKit app that runs a Swift Testing bundle inside a real UIApplication, so tests
// that need one (drawHierarchy, SwiftUI rendering) run too. Built and launched by
// scripts/test-ios-hosted.sh; not part of the package.
import Testing
import UIKit

final class TestHostDelegate: UIResponder, UIApplicationDelegate {
  func application(
    _ application: UIApplication,
    didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil
  ) -> Bool {
    guard let path = ProcessInfo.processInfo.environment["PATH_TEST_BUNDLE"],
      let bundle = Bundle(path: path), bundle.load()
    else {
      print("PATH_TEST_HOST could not load the test bundle")
      exit(70)
    }
    Task {
      let status: CInt = await __swiftPMEntryPoint(passing: nil)
      exit(status)
    }
    return true
  }
}

@main
enum TestHost {
  static func main() {
    UIApplicationMain(
      CommandLine.argc, CommandLine.unsafeArgv, nil, NSStringFromClass(TestHostDelegate.self))
  }
}
