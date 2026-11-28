#if canImport(UIKit)
  import PathCore
  import UIKit

  /// Turns single-finger touches seen by `UIApplication.sendEvent(_:)` into `$tap` and
  /// `$long_press` events.
  ///
  /// A touch that ends within 10 pt of where it began is a tap when it lasted less than 0.5 s
  /// and a long press otherwise. Scrolls cancel their touches and drags move too far, so neither
  /// counts; multi-touch sequences are ignored.
  @MainActor
  final class TapObserver {
    static let shared = TapObserver()

    static let maxMovement = 10.0
    /// UIKit's default `minimumPressDuration`: still touches held at least this long are long
    /// presses.
    static let longPressDuration = 0.5
    /// Per-tap main-thread budget (PLAN §3.2 rule 2).
    static let maxCallNanoseconds: UInt64 = 500_000
    private static let maxTrackedTouches = 8

    enum Phase {
      case began, ended, cancelled
    }

    /// One touch update, decoupled from `UITouch` so tests can drive the observer.
    struct Sample {
      var touch: ObjectIdentifier
      var phase: Phase
      /// Location in the window's coordinates.
      var point: CGPoint
      /// Seconds on the touch clock.
      var time: TimeInterval
      var view: UIView?
    }

    private struct Start {
      var point: CGPoint
      var time: TimeInterval
    }

    var environment: CaptureEnvironment
    var isEnabled = false
    /// The latest budget report, for tests and diagnostics.
    private(set) var lastReport: MainThreadBudget.Report?
    /// Taps skipped because the rolling main-thread budget was already used up.
    private(set) var skippedTaps = 0
    private var starts: [ObjectIdentifier: Start] = [:]
    private var rageTaps = RageTapDetector()

    init(environment: CaptureEnvironment = .live) {
      self.environment = environment
    }

    func observe(_ event: UIEvent) {
      guard isEnabled, event.type == .touches, let touches = event.allTouches else { return }
      guard touches.count == 1, let touch = touches.first else {
        starts.removeAll()
        return
      }
      let phase: Phase
      switch touch.phase {
      case .began: phase = .began
      case .ended: phase = .ended
      case .cancelled: phase = .cancelled
      default: return  // moves and stationary updates cost nothing
      }
      handle(
        Sample(
          touch: ObjectIdentifier(touch), phase: phase, point: touch.location(in: nil),
          time: touch.timestamp, view: touch.view))
    }

    func handle(_ sample: Sample) {
      guard isEnabled, !environment.isTripped() else { return }
      switch sample.phase {
      case .began:
        if starts.count >= Self.maxTrackedTouches { starts.removeAll() }
        starts[sample.touch] = Start(point: sample.point, time: sample.time)
      case .cancelled:
        starts[sample.touch] = nil
      case .ended:
        guard let start = starts.removeValue(forKey: sample.touch), let view = sample.view,
          let interaction = Self.interaction(from: start, to: sample)
        else { return }
        guard !environment.budget.isRollingBudgetExceeded() else {
          skippedTaps += 1
          return
        }
        lastReport =
          environment.budget.measure(maxCallNanoseconds: Self.maxCallNanoseconds) {
            record(view: view, sample: sample, interaction: interaction)
          }.report
      }
    }

    /// Nil for drags and for touches whose clock went backwards.
    private static func interaction(from start: Start, to end: Sample) -> WireElement.Interaction? {
      let dx = Double(end.point.x - start.point.x)
      let dy = Double(end.point.y - start.point.y)
      let duration = end.time - start.time
      guard duration >= 0, dx * dx + dy * dy <= maxMovement * maxMovement else { return nil }
      return duration < longPressDuration ? .tap : .longPress
    }

    private func record(view: UIView, sample: Sample, interaction: WireElement.Interaction) {
      let result = ViewCapture.capture(
        hitView: view, windowPoint: sample.point, interaction: interaction)
      // Only taps can be rage taps, as on Android.
      let isRage =
        interaction == .tap
        && rageTaps.register(
          time: sample.time, x: Double(sample.point.x), y: Double(sample.point.y))
          >= RageTapDetector.threshold
      let capture = result.capture
      environment.submit(
        .autocapture(
          properties: TapSignals.properties(isRage: isRage, isDead: result.isDead),
          element: { ElementBuilder.element(from: capture, interaction: interaction) }
        ))
    }
  }
#endif
