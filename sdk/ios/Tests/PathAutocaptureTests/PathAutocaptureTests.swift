import PathCore
import Testing

@MainActor
struct PathAutocaptureTests {
  @Test func captureTargetsCanUseTheSharedBudgetWithoutTestableImport() {
    let budget = MainThreadBudget(maxRollingPercent: 2) { 0 }

    let (_, report) = budget.measure(maxCallNanoseconds: 500_000) {}

    #expect(!report.isCallBudgetExceeded)
  }
}
