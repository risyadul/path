import Darwin

/// Tracks how much main-thread time Path spends, per call and over a rolling one-second window.
///
/// Visible to every target in the Path package (`package` access) but not to host apps.
/// Use a single shared instance for the whole SDK: every capture path (taps, screens, replay)
/// passes its own per-call limit to `measure(maxCallNanoseconds:_:)`, while all of them draw from
/// one rolling budget. Separate instances would each get the full rolling allowance and could
/// together exceed it.
@MainActor
package final class MainThreadBudget {
  /// Usage as of the end of the measured work. The call's own bookkeeping is charged afterwards,
  /// so it shows up in the next report rather than this one.
  package struct Report {
    package let elapsedNanoseconds: UInt64
    package let rollingNanoseconds: UInt64
    package let isCallBudgetExceeded: Bool
    package let isRollingBudgetExceeded: Bool
  }

  private static let windowNanoseconds: UInt64 = 1_000_000_000
  private static let timebase: mach_timebase_info_data_t = {
    var info = mach_timebase_info_data_t()
    mach_timebase_info(&info)
    return info
  }()

  private let maxRollingNanoseconds: Double
  private let nowNanoseconds: @MainActor () -> UInt64

  private var activeStart: UInt64?
  private var intervals: [(start: UInt64, end: UInt64)] = []
  private var firstInterval = 0
  private var completedNanoseconds: UInt64 = 0

  package init(
    maxRollingPercent: Double,
    nowNanoseconds: @escaping @MainActor () -> UInt64 = MainThreadBudget.monotonicNanoseconds
  ) {
    assert((0...100).contains(maxRollingPercent), "maxRollingPercent must be within 0...100")
    // NaN would disable the rolling check, so fail closed with a zero allowance instead.
    let percent = maxRollingPercent.isNaN ? 0 : min(max(maxRollingPercent, 0), 100)
    self.maxRollingNanoseconds = percent * (Double(Self.windowNanoseconds) / 100)
    self.nowNanoseconds = nowNanoseconds
  }

  /// Evicts samples that left the window, so it is a method rather than a computed property.
  /// Outside `measure`, its own main-thread time is charged to the rolling budget.
  package func isRollingBudgetExceeded() -> Bool {
    let entry = nowNanoseconds()
    let isExceeded = Double(rollingNanoseconds(at: entry)) > maxRollingNanoseconds
    if activeStart == nil {
      chargeBookkeeping(since: entry)
    }
    return isExceeded
  }

  package func measure<Value, Failure: Error>(
    maxCallNanoseconds: UInt64,
    _ work: () throws(Failure) -> Value
  ) throws(Failure) -> (value: Value, report: Report) {
    let start = nowNanoseconds()
    let isOutermost = activeStart == nil
    if isOutermost {
      activeStart = start
    }

    let result = Result(catching: work)
    let end = nowNanoseconds()
    assert(end >= start, "the clock must be monotonic")
    let elapsed = end - start
    if isOutermost {
      activeStart = nil
      if elapsed > 0 {
        intervals.append((start, end))
        completedNanoseconds += elapsed
      }
    }

    let rolling = rollingNanoseconds(at: end)
    let report = Report(
      elapsedNanoseconds: elapsed,
      rollingNanoseconds: rolling,
      isCallBudgetExceeded: elapsed > maxCallNanoseconds,
      isRollingBudgetExceeded: Double(rolling) > maxRollingNanoseconds
    )
    if isOutermost {
      chargeBookkeeping(since: end)
    }
    return (try result.get(), report)
  }

  /// Path's own bookkeeping also runs on the main thread, so it is charged to the rolling budget.
  /// Nested calls are already covered by the enclosing interval.
  private func chargeBookkeeping(since start: UInt64) {
    let now = nowNanoseconds()
    guard now > start else { return }
    // A live interval that ends exactly at `start` is contiguous with the bookkeeping, so extend it.
    if let last = intervals.last, last.end == start {
      intervals[intervals.count - 1].end = now
    } else {
      intervals.append((start, now))
    }
    completedNanoseconds += now - start
  }

  private func rollingNanoseconds(at now: UInt64) -> UInt64 {
    let cutoff = now - min(now, Self.windowNanoseconds)
    while firstInterval < intervals.count, intervals[firstInterval].end <= cutoff {
      let interval = intervals[firstInterval]
      completedNanoseconds -= interval.end - interval.start
      firstInterval += 1
    }

    var rolling = completedNanoseconds
    if firstInterval < intervals.count {
      let oldestStart = intervals[firstInterval].start
      rolling -= max(cutoff, oldestStart) - oldestStart
    }
    if let activeStart {
      // Nested calls share the enclosing interval so their time is counted once.
      rolling += now - max(cutoff, activeStart)
    }

    // Compact in batches so evicting a sample does not shift the remaining samples.
    if firstInterval > 0, firstInterval == intervals.count {
      intervals.removeAll(keepingCapacity: true)
      firstInterval = 0
    } else if firstInterval >= 64, firstInterval >= intervals.count - firstInterval {
      intervals.removeFirst(firstInterval)
      firstInterval = 0
    }
    return rolling
  }

  private static func monotonicNanoseconds() -> UInt64 {
    let timebase = Self.timebase
    let ticks = mach_absolute_time()
    guard timebase.numer != timebase.denom else { return ticks }

    let scaled = ticks.multipliedFullWidth(by: UInt64(timebase.numer))
    return UInt64(timebase.denom).dividingFullWidth(scaled).quotient
  }
}
