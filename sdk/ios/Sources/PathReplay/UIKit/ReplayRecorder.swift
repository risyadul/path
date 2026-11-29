#if canImport(UIKit) && !os(watchOS)
  import PathAutocapture
  import PathCore
  import QuartzCore
  import UIKit

  /// The main-thread half of replay: decides when to capture, captures within the budget and
  /// hands everything else to the pipeline.
  ///
  /// Budget: at most 4 ms of main-thread time per capture, measured with the shared
  /// `MainThreadBudget` (2% of the trailing second across all Path modules). The draw is
  /// skipped, never started, when the measured `drawHierarchy` cost (smoothed, and kept from
  /// earlier launches of this build) would not fit; the hierarchy pass stops early when it would
  /// leave too little time for the draw. One capture over budget is thrown away, never encoded,
  /// and stops replay for this process and, on disk, for this app build for seven days, as does
  /// a draw estimate that leaves no time for the hierarchy pass.
  @MainActor
  final class ReplayRecorder {
    static let maxCaptureNanoseconds: UInt64 = 4_000_000
    /// Kept for the hierarchy pass; a draw estimate above the rest is over budget.
    static let minScanNanoseconds: UInt64 = 1_000_000
    /// Reserved for the draw before the first one is measured.
    static let initialDrawReserve: UInt64 = 1_500_000
    /// Consecutive aborted hierarchy passes (too many views to finish in time) before replay
    /// stops for the session, since each one costs main-thread time without producing a frame.
    static let maxConsecutiveAborts = 5

    struct Counters: Equatable {
      var captures = 0
      var skippedRollingBudget = 0
      var skippedInFlight = 0
      var aborted = 0
      var overBudget = 0
      /// The hierarchy pass left too little time for the draw, which was skipped.
      var skippedDraws = 0
      var drawFailures = 0
      var securePlaceholders = 0
      /// Skipped because something on screen was moving (see `HierarchyScanner`).
      var skippedAnimating = 0
    }

    let pipeline: ReplayPipeline
    let budget: MainThreadBudget
    let scheduler: CaptureScheduler
    let scanner: HierarchyScanner
    let capturer: FrameCapturer
    let touches = TouchRecorder()
    let keyboard = KeyboardAnimationTracker()
    private(set) var settings: RecordingSettings?
    private(set) var counters = Counters()
    /// Main-thread nanoseconds of recent captures, for diagnostics and tests.
    private(set) var recentCaptureNanoseconds: [UInt64] = []
    private var isAppActive = true
    private var isFrameInFlight = false
    private var consecutiveAborts = 0
    /// Smoothed cost of `drawHierarchy`; nil until measured or known from an earlier launch.
    private var drawEstimate: UInt64?
    /// Captures do not fit the budget on this device: nothing is drawn again in this process.
    private var isOverBudget = false
    private var observers: [NSObjectProtocol] = []
    private var lifecycle: AppLifecycle?
    let nowNanoseconds: () -> UInt64
    /// `maxCaptureNanoseconds` in production; tests that need a real `drawHierarchy` on the
    /// simulator (where it costs about 20 ms) raise it.
    let captureBudgetNanoseconds: UInt64

    init(
      pipeline: ReplayPipeline, budget: MainThreadBudget = .shared,
      capturer: FrameCapturer = FrameCapturer(),
      notificationCenter: NotificationCenter = .default,
      captureBudgetNanoseconds: UInt64 = ReplayRecorder.maxCaptureNanoseconds,
      nowNanoseconds: @escaping () -> UInt64 = { DispatchTime.now().uptimeNanoseconds }
    ) {
      self.pipeline = pipeline
      self.budget = budget
      self.capturer = capturer
      self.nowNanoseconds = nowNanoseconds
      self.captureBudgetNanoseconds = captureBudgetNanoseconds
      scanner = HierarchyScanner(nowNanoseconds: nowNanoseconds)
      scheduler = CaptureScheduler()
      scheduler.onCapture = { [unowned self] in captureIfPossible() }
      touches.onTouch = { [unowned self] in scheduler.markDirty() }
      touches.handOff = { [pipeline] in pipeline.append($0) }
      keyboard.onSettled = { [unowned self] in scheduler.markDirty() }
      keyboard.start(center: notificationCenter)
    }

    /// Installs the UIKit hooks and lifecycle observers. Throws when a hook cannot be installed.
    func install() throws {
      try PathTouchEvents.observe { [weak self] event in self?.touches.observe(event) }
      try ReplaySwizzler.hookLayoutSubviews()
      let center = NotificationCenter.default
      observers.append(
        center.addObserver(
          forName: UIApplication.willResignActiveNotification, object: nil, queue: .main
        ) { [weak self] _ in MainActor.assumeIsolated { self?.setAppActive(false) } })
      let pipeline = pipeline
      lifecycle = AppLifecycle(
        onForeground: { [weak self] in
          DispatchQueue.main.async { MainActor.assumeIsolated { self?.setAppActive(true) } }
          pipeline.enterForeground()
        },
        onBackground: { [weak self] done in
          DispatchQueue.main.async {
            MainActor.assumeIsolated {
              self?.setAppActive(false)
              self?.touches.flush()
              pipeline.enterBackground(done: done)
            }
          }
        })
      isAppActive = UIApplication.shared.applicationState == .active
    }

    func apply(_ decision: ReplayDecision) {
      let next = decision.settings
      if next?.sessionID != settings?.sessionID {
        consecutiveAborts = 0
      }
      settings = next
      guard let next, !PathKillSwitch.isTripped, !isOverBudget else { return stopRecording() }
      if drawEstimate == nil { drawEstimate = next.drawEstimateNanoseconds }
      scanner.traits.setRules(next.rules)
      touches.isEnabled = true
      scheduler.start(maxFPS: next.maxFPS)
    }

    func screenChanged() {
      scheduler.markDirty()
    }

    private func stopRecording() {
      touches.flush()
      touches.isEnabled = false
      touches.reset()
      scheduler.stop()
    }

    private func setAppActive(_ isActive: Bool) {
      isAppActive = isActive
      if isActive { scheduler.markDirty() } else { touches.flush() }
    }

    // MARK: Capture

    private func captureIfPossible() -> CaptureScheduler.Outcome {
      guard settings != nil, isAppActive else { return .finished }
      guard !PathKillSwitch.isTripped else {
        stopRecording()
        return .finished
      }
      guard !isFrameInFlight else {
        counters.skippedInFlight += 1
        return .retry
      }
      guard let window = Self.keyWindow() else { return .finished }
      touches.window = window
      guard !budget.isRollingBudgetExceeded() else {
        counters.skippedRollingBudget += 1
        return .retry
      }
      touches.flush()
      return capture(window)
    }

    /// Captures `window` now, within the per-capture budget.
    @discardableResult
    func capture(_ window: UIWindow) -> CaptureScheduler.Outcome {
      guard !isOverBudget else { return .finished }
      if PathSecureScreen.isSecure(window) {
        // Nothing is drawn, so no pixels of the screen exist anywhere.
        counters.securePlaceholders += 1
        pipeline.submitSecurePlaceholder(
          timestampMs: ReplayPipeline.milliseconds(Date()),
          viewport: ReplayViewport(
            width: Float(window.bounds.width), height: Float(window.bounds.height)))
        return .finished
      }
      if keyboard.isAnimating || Self.isTransitioning(window) {
        counters.skippedAnimating += 1
        return .animating
      }
      let (attempt, report) = budget.measure(maxCallNanoseconds: captureBudgetNanoseconds) {
        captureFrame(window)
      }
      counters.captures += 1
      recordTiming(report.elapsedNanoseconds)
      let frame: CapturedFrame
      switch attempt {
      case .animating:
        counters.skippedAnimating += 1
        return .animating
      case .none:
        if report.isCallBudgetExceeded { overBudget(nil) }
        return .finished
      case .overBudget:
        overBudget(nil)
        return .finished
      case .frame(let captured):
        if report.isCallBudgetExceeded {
          overBudget(captured)
          return .finished
        }
        frame = captured
      }
      isFrameInFlight = true
      let bitmap = frame.bitmap
      pipeline.submit(frame) { [weak self] in
        self?.isFrameInFlight = false
        self?.capturer.recycle(bitmap)
      }
      return .finished
    }

    /// One over-budget capture is enough: replay stops for this process, and the pipeline keeps
    /// the verdict for this app build.
    private func overBudget(_ frame: CapturedFrame?) {
      counters.overBudget += 1
      if let frame { capturer.recycle(frame.bitmap) }
      isOverBudget = true
      pipeline.markOverBudget(drawEstimateNanoseconds: drawEstimate)
      settings = nil
      stopRecording()
    }

    private enum Attempt {
      case frame(CapturedFrame)
      /// Something moved; the window was not drawn.
      case animating
      /// Nothing to submit (aborted pass, skipped or failed draw).
      case none
      /// The draw estimate alone leaves no room for a capture; nothing was drawn.
      case overBudget
    }

    private func captureFrame(_ window: UIWindow) -> Attempt {
      let start = nowNanoseconds()
      guard let geometry = FrameCapturer.geometry(for: window.bounds) else { return .none }
      let reserve = drawEstimate ?? Self.initialDrawReserve
      if reserve > captureBudgetNanoseconds - Self.minScanNanoseconds { return .overBudget }
      let deadline = start + captureBudgetNanoseconds - reserve
      let scan = scanner.scan(window, deadline: deadline)
      if scan.isAnimating { return .animating }
      if scan.isAborted {
        counters.aborted += 1
        consecutiveAborts += 1
        if consecutiveAborts >= Self.maxConsecutiveAborts {
          pipeline.disableForSession(reason: "hierarchy_too_large")
          settings = nil
          stopRecording()
        }
        return .none
      }
      consecutiveAborts = 0
      let drawStart = nowNanoseconds()
      // Checked before drawing, never after: a pass that ran long leaves no room for the draw.
      if let drawEstimate, drawStart - start + drawEstimate > captureBudgetNanoseconds {
        counters.skippedDraws += 1
        return .none
      }
      guard let bitmap = capturer.draw(window, geometry: geometry) else {
        counters.drawFailures += 1
        return .none
      }
      let drawCost = nowNanoseconds() - drawStart
      let estimate = drawEstimate.map { ($0 * 3 + drawCost) / 4 } ?? drawCost
      drawEstimate = estimate
      pipeline.reportDrawCost(nanoseconds: estimate)
      let scale = geometry.scale
      let masks = scan.masks.map {
        CGRect(
          x: $0.minX * scale, y: $0.minY * scale, width: $0.width * scale, height: $0.height * scale
        )
      }
      let bounds = window.bounds
      return .frame(
        CapturedFrame(
          bitmap: bitmap, masks: masks, timestampMs: ReplayPipeline.milliseconds(Date()),
          viewport: ReplayViewport(width: Float(bounds.width), height: Float(bounds.height)),
          pxPerPoint: Float(scale)))
    }

    private func recordTiming(_ nanoseconds: UInt64) {
      if recentCaptureNanoseconds.count >= 128 { recentCaptureNanoseconds.removeFirst() }
      recentCaptureNanoseconds.append(nanoseconds)
    }

    /// A navigation, tab or presentation transition is running for a visible view controller.
    static func isTransitioning(_ window: UIWindow) -> Bool {
      var controller = window.rootViewController
      var depth = 0
      while let current = controller, depth < 16 {
        depth += 1
        if current.transitionCoordinator != nil { return true }
        if let presented = current.presentedViewController {
          controller = presented
        } else if let navigation = current as? UINavigationController {
          controller = navigation.topViewController
        } else if let tabs = current as? UITabBarController {
          controller = tabs.selectedViewController
        } else {
          controller = nil
        }
      }
      return false
    }

    static func keyWindow() -> UIWindow? {
      for scene in UIApplication.shared.connectedScenes
      where scene.activationState == .foregroundActive {
        guard let scene = scene as? UIWindowScene else { continue }
        if let window = scene.windows.first(where: \.isKeyWindow) { return window }
      }
      return nil
    }
  }
#endif
