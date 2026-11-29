#if canImport(UIKit)
  import PathCore
  import UIKit

  @testable import PathAutocapture

  /// A window with `UIWindow > UIView (root) > UIStackView > …` for capture tests.
  @MainActor
  struct ViewFixture {
    let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
    let root = UIView(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
    let stack = UIStackView(frame: CGRect(x: 10, y: 100, width: 370, height: 600))

    init() {
      window.addSubview(UIView())  // so the root's index is 1
      window.addSubview(root)
      root.addSubview(stack)
    }

    func add<View: UIView>(_ view: View, frame: CGRect = CGRect(x: 0, y: 0, width: 100, height: 40))
      -> View
    {
      view.frame = frame
      stack.addSubview(view)
      return view
    }

    /// The centre of `view` in window coordinates.
    func center(of view: UIView) -> CGPoint {
      view.convert(CGPoint(x: view.bounds.midX, y: view.bounds.midY), to: nil)
    }
  }

  /// A test clock for `MainThreadBudget`.
  @MainActor
  final class BudgetClock {
    var nanoseconds: UInt64 = 1_000_000_000
  }

  @MainActor
  final class TestEnvironment {
    let recorder = CommandRecorder()
    let clock = BudgetClock()
    var isTripped = false
    var tripErrors: [any Error] = []

    func make(maxRollingPercent: Double = 100, realClock: Bool = false) -> CaptureEnvironment {
      let clock = clock
      let budget =
        realClock
        ? MainThreadBudget(maxRollingPercent: maxRollingPercent)
        : MainThreadBudget(maxRollingPercent: maxRollingPercent) { clock.nanoseconds }
      return CaptureEnvironment(
        submit: recorder.submit,
        // Weak: `InstallTests` leaves the real hooks installed after its environment is gone,
        // and a released environment then reads as tripped so the hooks do nothing.
        isTripped: { [weak self] in self?.isTripped ?? true },
        trip: { [weak self] in self?.tripErrors.append($0) },
        budget: budget
      )
    }
  }
#endif
