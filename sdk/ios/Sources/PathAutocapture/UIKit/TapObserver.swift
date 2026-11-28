#if canImport(UIKit)
  import PathCore
  import UIKit

  /// Turns single-finger touches seen by `UIApplication.sendEvent(_:)` into tap events.
  ///
  /// A tap is a touch that ends within 0.5 s and 10 pt of where it began. Scrolls cancel their
  /// touches and drags move too far, so neither counts; multi-touch sequences are ignored.
  @MainActor
  final class TapObserver {
    static let shared = TapObserver()

    static let maxMovement = 10.0
    static let maxDuration = 0.5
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
          Self.isTap(from: start, to: sample)
        else { return }
        guard !environment.budget.isRollingBudgetExceeded() else {
          skippedTaps += 1
          return
        }
        lastReport =
          environment.budget.measure(maxCallNanoseconds: Self.maxCallNanoseconds) {
            record(view: view, sample: sample)
          }.report
      }
    }

    private static func isTap(from start: Start, to end: Sample) -> Bool {
      let dx = Double(end.point.x - start.point.x)
      let dy = Double(end.point.y - start.point.y)
      let duration = end.time - start.time
      return duration >= 0 && duration <= maxDuration
        && dx * dx + dy * dy <= maxMovement * maxMovement
    }

    private func record(view: UIView, sample: Sample) {
      let result = ViewCapture.capture(hitView: view, windowPoint: sample.point)
      let rageCount = rageTaps.register(
        time: sample.time, x: Double(sample.point.x), y: Double(sample.point.y))
      let capture = result.capture
      environment.submit(
        .autocapture(
          properties: TapSignals.properties(rageCount: rageCount, isDead: result.isDead),
          element: { ElementBuilder.element(from: capture) }
        ))
    }
  }
#endif
