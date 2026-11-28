import Testing

@testable import PathCore

@MainActor
struct MainThreadBudgetTests {
  private static let callLimit: UInt64 = 4_000_000

  private final class Clock {
    var now: UInt64 = 0
  }

  @Test func returnsValueAndReportsCallLimitIndependently() {
    let (budget, clock) = makeBudget()

    let (value, report) = budget.measure(maxCallNanoseconds: Self.callLimit) {
      clock.now += 4_000_001
      return "captured"
    }

    #expect(value == "captured")
    #expect(report.elapsedNanoseconds == 4_000_001)
    #expect(report.rollingNanoseconds == 4_000_001)
    #expect(report.isCallBudgetExceeded)
    #expect(!report.isRollingBudgetExceeded)
  }

  @Test func reportsRollingLimitWhenIndividuallyCheapCallsAddUp() {
    let (budget, clock) = makeBudget()

    for callCount in 1...5 {
      let (_, report) = budget.measure(maxCallNanoseconds: Self.callLimit) {
        clock.now += 4_000_000
      }
      #expect(report.rollingNanoseconds == UInt64(callCount) * 4_000_000)
      #expect(!report.isCallBudgetExceeded)
      #expect(!report.isRollingBudgetExceeded)
      clock.now += 10_000_000
    }

    let (_, overLimit) = budget.measure(maxCallNanoseconds: Self.callLimit) { clock.now += 1 }
    #expect(overLimit.rollingNanoseconds == 20_000_001)
    #expect(!overLimit.isCallBudgetExceeded)
    #expect(overLimit.isRollingBudgetExceeded)
    #expect(budget.isRollingBudgetExceeded())
  }

  @Test func clipsAnIntervalAtTheWindowBoundaryAndAgesOutIdleWork() {
    let (budget, clock) = makeBudget()
    clock.now = 100_000_000
    _ = budget.measure(maxCallNanoseconds: Self.callLimit) { clock.now += 30_000_000 }

    clock.now = 1_109_999_999
    #expect(budget.isRollingBudgetExceeded())
    clock.now += 1
    #expect(!budget.isRollingBudgetExceeded())

    let (_, partial) = budget.measure(maxCallNanoseconds: Self.callLimit) {}
    #expect(partial.rollingNanoseconds == 20_000_000)

    clock.now = 1_130_000_000
    let (_, expired) = budget.measure(maxCallNanoseconds: Self.callLimit) {}
    #expect(expired.rollingNanoseconds == 0)
  }

  @Test func limitsAWorkItemLongerThanASecondToOneSecondInTheWindow() {
    let clock = Clock()
    let budget = MainThreadBudget(maxRollingPercent: 100) { clock.now }

    let (_, report) = budget.measure(maxCallNanoseconds: Self.callLimit) {
      clock.now += 1_500_000_000
    }

    #expect(report.elapsedNanoseconds == 1_500_000_000)
    #expect(report.rollingNanoseconds == 1_000_000_000)
    #expect(report.isCallBudgetExceeded)
    #expect(!report.isRollingBudgetExceeded)
  }

  @Test func nestedMeasurementsShareTheOuterInterval() {
    let (budget, clock) = makeBudget()
    _ = budget.measure(maxCallNanoseconds: Self.callLimit) { clock.now += 14_000_000 }

    let (inner, outer) = budget.measure(maxCallNanoseconds: Self.callLimit) {
      clock.now += 3_000_000
      let (_, inner) = budget.measure(maxCallNanoseconds: Self.callLimit) { clock.now += 3_000_000 }
      #expect(!budget.isRollingBudgetExceeded())
      clock.now += 1
      #expect(budget.isRollingBudgetExceeded())
      return inner
    }

    #expect(inner.elapsedNanoseconds == 3_000_000)
    #expect(inner.rollingNanoseconds == 20_000_000)
    #expect(!inner.isCallBudgetExceeded)
    #expect(!inner.isRollingBudgetExceeded)
    #expect(outer.elapsedNanoseconds == 6_000_001)
    #expect(outer.rollingNanoseconds == 20_000_001)
    #expect(outer.isCallBudgetExceeded)
    #expect(outer.isRollingBudgetExceeded)
  }

  @Test func thrownWorkStillCountsAndPropagatesTheError() {
    enum WorkError: Error { case interrupted }
    let (budget, clock) = makeBudget()

    #expect(throws: WorkError.interrupted) {
      try budget.measure(maxCallNanoseconds: Self.callLimit) { () throws(WorkError) in
        clock.now += 21_000_000
        throw .interrupted
      }
    }

    let (_, next) = budget.measure(maxCallNanoseconds: Self.callLimit) { clock.now += 1 }
    #expect(next.rollingNanoseconds == 21_000_001)
    #expect(next.isRollingBudgetExceeded)
  }

  @Test func retainsLiveSamplesWhenCompactingTheWindow() {
    let (budget, clock) = makeBudget()
    for _ in 0..<130 {
      _ = budget.measure(maxCallNanoseconds: Self.callLimit) { clock.now += 1_000_000 }
      clock.now += 1_000_000
    }

    clock.now = 1_130_000_000
    let (_, compacted) = budget.measure(maxCallNanoseconds: Self.callLimit) {}
    #expect(compacted.rollingNanoseconds == 65_000_000)

    clock.now = 1_260_000_000
    let (_, replenished) = budget.measure(maxCallNanoseconds: Self.callLimit) {
      clock.now += 1_000_000
    }
    #expect(replenished.rollingNanoseconds == 1_000_000)
  }

  @Test func zeroLimitsAllowZeroTimeAndRejectPositiveTime() {
    let clock = Clock()
    let budget = MainThreadBudget(maxRollingPercent: 0) { clock.now }

    let (_, zero) = budget.measure(maxCallNanoseconds: 0) {}
    #expect(!zero.isCallBudgetExceeded)
    #expect(!zero.isRollingBudgetExceeded)

    let (_, positive) = budget.measure(maxCallNanoseconds: 0) { clock.now += 1 }
    #expect(positive.isCallBudgetExceeded)
    #expect(positive.isRollingBudgetExceeded)
  }

  @Test func defaultClockProducesAWindowWithinTheMeasuredElapsedTime() {
    let budget = MainThreadBudget(maxRollingPercent: 100)

    let (_, report) = budget.measure(maxCallNanoseconds: .max) {}

    #expect(report.rollingNanoseconds == min(report.elapsedNanoseconds, 1_000_000_000))
    #expect(!report.isCallBudgetExceeded)
    #expect(!report.isRollingBudgetExceeded)
  }

  @Test func capsAnActiveOuterCallThatStartedBeforeTheWindow() {
    let clock = Clock()
    let budget = MainThreadBudget(maxRollingPercent: 100) { clock.now }

    let (inner, _) = budget.measure(maxCallNanoseconds: .max) {
      clock.now += 1_200_000_000
      let (_, inner) = budget.measure(maxCallNanoseconds: .max) {}
      return inner
    }

    #expect(inner.rollingNanoseconds == 1_000_000_000)
  }

  @Test func innerThrowCaughtByTheOuterCallIsCountedOnce() {
    enum WorkError: Error { case interrupted }
    let (budget, clock) = makeBudget()

    _ = budget.measure(maxCallNanoseconds: Self.callLimit) {
      clock.now += 1_000_000
      do {
        _ = try budget.measure(maxCallNanoseconds: Self.callLimit) { () throws(WorkError) in
          clock.now += 1_000_000
          throw .interrupted
        }
      } catch {}
      clock.now += 1_000_000
    }

    let (_, next) = budget.measure(maxCallNanoseconds: Self.callLimit) {}
    #expect(next.rollingNanoseconds == 3_000_000)
  }

  @Test func chargesItsOwnBookkeepingToTheRollingBudget() {
    let clock = Clock()
    let budget = MainThreadBudget(maxRollingPercent: 100) {
      defer { clock.now += 10 }
      return clock.now
    }

    let (_, first) = budget.measure(maxCallNanoseconds: .max) {}
    #expect(first.elapsedNanoseconds == 10)

    let (_, second) = budget.measure(maxCallNanoseconds: .max) {}
    #expect(second.rollingNanoseconds == 30)
  }

  @Test func oneInstanceAppliesEachCallsOwnLimitToASharedRollingBudget() {
    let (budget, clock) = makeBudget()

    let (_, tap) = budget.measure(maxCallNanoseconds: 500_000) { clock.now += 600_000 }
    let (_, capture) = budget.measure(maxCallNanoseconds: 4_000_000) { clock.now += 3_000_000 }

    #expect(tap.isCallBudgetExceeded)
    #expect(!capture.isCallBudgetExceeded)
    #expect(capture.rollingNanoseconds == 3_600_000)
  }

  @Test func chargesTheRollingCheckItselfOutsideAMeasurement() {
    let clock = Clock()
    let budget = MainThreadBudget(maxRollingPercent: 100) {
      defer { clock.now += 10 }
      return clock.now
    }

    _ = budget.isRollingBudgetExceeded()
    let (_, next) = budget.measure(maxCallNanoseconds: .max) {}
    #expect(next.rollingNanoseconds == 20)
  }

  private func makeBudget() -> (MainThreadBudget, Clock) {
    let clock = Clock()
    let budget = MainThreadBudget(maxRollingPercent: 2) { clock.now }
    return (budget, clock)
  }
}
