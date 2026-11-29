#if canImport(UIKit) && !os(watchOS)
  import QuartzCore
  import UIKit

  /// Set from UIKit hooks without any isolation check: a plain store is the only work done
  /// on layout. Read and cleared by `RunLoopProbe` on the main thread.
  enum ReplayDirtyFlag {
    nonisolated(unsafe) static var isSet = false
  }

  /// Watches the main run loop with two timestamps per iteration: how long the main thread
  /// slept before waking, and how long it then stayed busy. No other work runs per frame.
  final class RunLoopProbe {
    private(set) var lastSleep: CFTimeInterval = 0
    private(set) var lastBusy: CFTimeInterval = 0
    private(set) var lastSlowAt: CFTimeInterval = -.infinity
    private var wokeAt: CFTimeInterval = CACurrentMediaTime()
    private var sleptAt: CFTimeInterval = CACurrentMediaTime()
    private var observer: CFRunLoopObserver?
    let slowIterationThreshold: CFTimeInterval
    /// Called before the run loop sleeps when a hook marked the screen dirty.
    var onDirty: () -> Void = {}

    init(slowIterationThreshold: CFTimeInterval = 1.0 / 60) {
      self.slowIterationThreshold = slowIterationThreshold
    }

    func start() {
      guard observer == nil else { return }
      let activities =
        CFRunLoopActivity.beforeWaiting.rawValue | CFRunLoopActivity.afterWaiting.rawValue
      // Ordered after Core Animation's commit, so layout done in this iteration is visible.
      let observer = CFRunLoopObserverCreateWithHandler(
        kCFAllocatorDefault, activities, true, CFIndex(Int32.max)
      ) { [unowned self] _, activity in
        let now = CACurrentMediaTime()
        if activity == .afterWaiting {
          lastSleep = now - sleptAt
          wokeAt = now
        } else {
          lastBusy = now - wokeAt
          sleptAt = now
          if lastBusy > slowIterationThreshold { lastSlowAt = now }
          if ReplayDirtyFlag.isSet {
            ReplayDirtyFlag.isSet = false
            onDirty()
          }
        }
      }
      CFRunLoopAddObserver(CFRunLoopGetMain(), observer, .commonModes)
      self.observer = observer
    }

    func stop() {
      guard let observer else { return }
      CFRunLoopRemoveObserver(CFRunLoopGetMain(), observer, .commonModes)
      self.observer = nil
    }
  }

  /// Decides when to capture: only after the screen was marked dirty, at most `maxFPS` times a
  /// second, from a timer that runs in the default run loop mode (so never while the user is
  /// scrolling or dragging), and only when the main thread was idle and the last iteration
  /// was not slow. A main thread that stays busy is never captured: the check backs off and
  /// waits. One extra check follows each capture to catch the end of animations.
  @MainActor
  final class CaptureScheduler {
    enum Outcome {
      /// The capture ran or was skipped for good; wait for the next dirty mark.
      case finished
      /// Try again shortly, still dirty.
      case retry
      /// Something on screen is moving; try again once it has had time to settle.
      case animating
    }

    static let idleSleepThreshold: CFTimeInterval = 0.02
    static let busyRetryDelay: TimeInterval = 0.1
    /// Longer than a busy retry, so a looping animation costs at most a few partial passes a
    /// second.
    static let animationRetryDelay: TimeInterval = 0.3
    /// Retries while the main thread stays busy back off up to this.
    static let maxBusyRetryDelay: TimeInterval = 1
    static let settleDelay: TimeInterval = 0.6

    let probe: RunLoopProbe
    var minInterval: CFTimeInterval = 1
    var onCapture: () -> Outcome = { .finished }
    private(set) var isDirty = false
    private var isRunning = false
    private var lastCaptureAt: CFTimeInterval = -.infinity
    private var busyRetryDelay = CaptureScheduler.busyRetryDelay
    private var timer: Timer?
    private var timerFireAt: CFTimeInterval = .infinity
    private var settleTimer: Timer?
    private var needsSettleCheck = false

    init(probe: RunLoopProbe = RunLoopProbe()) {
      self.probe = probe
      probe.onDirty = { [weak self] in
        MainActor.assumeIsolated { self?.markDirty() }
      }
    }

    func start(maxFPS: Int) {
      minInterval = 1 / CFTimeInterval(max(1, maxFPS))
      guard !isRunning else { return }
      isRunning = true
      probe.start()
      markDirty()
    }

    func stop() {
      isRunning = false
      isDirty = false
      probe.stop()
      cancelTimer()
      settleTimer?.invalidate()
      settleTimer = nil
    }

    /// `isSettle` marks the follow-up check, which does not schedule another one.
    func markDirty(isSettle: Bool = false) {
      guard isRunning else { return }
      if !isSettle { needsSettleCheck = true }
      let now = CACurrentMediaTime()
      isDirty = true
      arm(at: max(now, lastCaptureAt + minInterval))
    }

    private func arm(at time: CFTimeInterval) {
      guard timer == nil || time < timerFireAt else { return }
      cancelTimer()
      timerFireAt = time
      let delay = max(0, time - CACurrentMediaTime())
      let timer = Timer(timeInterval: delay, repeats: false) { [weak self] _ in
        MainActor.assumeIsolated { self?.fire() }
      }
      timer.tolerance = min(0.05, minInterval / 4)
      // Default mode only: the timer waits while a scroll view tracks or decelerates.
      RunLoop.main.add(timer, forMode: .default)
      self.timer = timer
    }

    private func cancelTimer() {
      timer?.invalidate()
      timer = nil
      timerFireAt = .infinity
    }

    private func fire() {
      timer = nil
      timerFireAt = .infinity
      guard isRunning, isDirty else { return }
      let now = CACurrentMediaTime()
      if now < lastCaptureAt + minInterval {
        return arm(at: lastCaptureAt + minInterval)
      }
      guard
        Self.canCapture(
          lastSleep: probe.lastSleep, lastBusy: probe.lastBusy, lastSlowAt: probe.lastSlowAt,
          now: now, slowIterationThreshold: probe.slowIterationThreshold)
      else {
        arm(at: now + busyRetryDelay)
        busyRetryDelay = min(busyRetryDelay * 2, Self.maxBusyRetryDelay)
        return
      }
      busyRetryDelay = Self.busyRetryDelay
      switch onCapture() {
      case .retry:
        arm(at: now + Self.busyRetryDelay)
      case .animating:
        arm(at: now + Self.animationRetryDelay)
      case .finished:
        isDirty = false
        lastCaptureAt = now
        if needsSettleCheck {
          needsSettleCheck = false
          scheduleSettleCheck()
        }
      }
    }

    /// The main thread slept long enough before its last iteration and no recent iteration was
    /// slow. There is no exception for a thread that stays busy.
    static func canCapture(
      lastSleep: CFTimeInterval, lastBusy: CFTimeInterval, lastSlowAt: CFTimeInterval,
      now: CFTimeInterval, slowIterationThreshold: CFTimeInterval
    ) -> Bool {
      let wasSlow = lastBusy > slowIterationThreshold || now - lastSlowAt < busyRetryDelay
      return !wasSlow && lastSleep >= idleSleepThreshold
    }

    private func scheduleSettleCheck() {
      settleTimer?.invalidate()
      let timer = Timer(timeInterval: Self.settleDelay, repeats: false) { [weak self] _ in
        MainActor.assumeIsolated {
          self?.settleTimer = nil
          self?.markDirty(isSettle: true)
        }
      }
      RunLoop.main.add(timer, forMode: .default)
      settleTimer = timer
    }
  }
#endif
