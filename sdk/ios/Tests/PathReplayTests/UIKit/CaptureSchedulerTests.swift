#if canImport(UIKit)
  import QuartzCore
  import Testing

  @testable import PathReplay

  @MainActor
  @Suite("Replay capture scheduling (UIKit)")
  struct CaptureSchedulerTests {
    private func canCapture(
      lastSleep: CFTimeInterval, lastBusy: CFTimeInterval = 0.002,
      lastSlowAt: CFTimeInterval = -.infinity, now: CFTimeInterval = 100
    ) -> Bool {
      CaptureScheduler.canCapture(
        lastSleep: lastSleep, lastBusy: lastBusy, lastSlowAt: lastSlowAt, now: now,
        slowIterationThreshold: 1.0 / 60)
    }

    @Test func capturesOnlyWhenTheMainThreadWasIdle() {
      #expect(canCapture(lastSleep: 0.05))
      #expect(!canCapture(lastSleep: 0.001))
    }

    @Test func neverCapturesAfterASlowIteration() {
      #expect(!canCapture(lastSleep: 0.05, lastBusy: 0.03))
      #expect(!canCapture(lastSleep: 0.05, lastSlowAt: 99.95))
      #expect(canCapture(lastSleep: 0.05, lastSlowAt: 99))
    }

    /// No exception for a main thread that stays busy: the capture waits, however long.
    @Test func aBusyMainThreadIsNeverCapturedAfterWaiting() {
      #expect(CaptureScheduler.maxBusyRetryDelay >= CaptureScheduler.busyRetryDelay)
      for now in stride(from: 100.0, through: 160, by: 5) {
        #expect(!canCapture(lastSleep: 0.004, now: now))
      }
    }
  }
#endif
