import Foundation
import Testing

@testable import PathCore

@MainActor
struct MainThreadCostTests {
  /// The main-thread part of setup and capture is a timestamp plus a queue hand-off.
  @Test func setupAndCaptureStayWellUnderTwoMilliseconds() {
    let harness = EngineHarness()
    let budget = MainThreadBudget(maxRollingPercent: 100)
    let (_, setup) = budget.measure(maxCallNanoseconds: 2_000_000) {
      harness.setUp()
    }
    #expect(!setup.isCallBudgetExceeded, "setup took \(setup.elapsedNanoseconds) ns")

    var worst: UInt64 = 0
    for index in 0..<200 {
      let (_, report) = budget.measure(maxCallNanoseconds: 500_000) {
        harness.engine.submit(.track("Tap", properties: ["index": "\(index)", "screen": "Home"]))
      }
      worst = max(worst, report.elapsedNanoseconds)
    }
    #expect(worst < 500_000, "slowest track hand-off took \(worst) ns")
  }
}
