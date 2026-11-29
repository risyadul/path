#if canImport(UIKit) && !os(watchOS)
  import PathAutocapture
  import UIKit

  /// Turns touches seen by `UIApplication.sendEvent(_:)` into touch records. Only touches in the
  /// recorded window count, never the keyboard's. Moves are coalesced to 10 per second per
  /// finger. Records are buffered on the main thread and handed over in batches.
  ///
  /// Nothing is recorded while the screen is secure (see `PathSecureScreen.isSecure`), and a
  /// finger that comes down on a masked view (a PIN pad, a secure field) is ignored until it
  /// lifts, so the trail never reveals what was typed there.
  @MainActor
  final class TouchRecorder {
    static let moveInterval: TimeInterval = 0.1
    static let maxBuffered = 256
    static let handOffThreshold = 32

    /// One touch update, decoupled from `UITouch` so tests can drive the recorder.
    struct Sample {
      var touch: ObjectIdentifier
      var phase: UITouch.Phase
      /// In the window's coordinates.
      var location: CGPoint
      var timestamp: TimeInterval
      var view: UIView?
    }

    /// The window frames are captured from.
    weak var window: UIWindow?
    var isEnabled = false
    var onTouch: () -> Void = {}
    var handOff: ([ReplayRecord]) -> Void = { _ in }
    var now: () -> Date = { Date() }

    private var buffer: [ReplayRecord] = []
    private var pointers: [ObjectIdentifier: (id: UInt32, lastMove: TimeInterval)] = [:]
    private var nextPointerID: UInt32 = 0

    func observe(_ event: UIEvent) {
      guard isEnabled, event.type == .touches, let window, let touches = event.allTouches else {
        return
      }
      var samples: [Sample] = []
      for touch in touches where touch.window === window {
        samples.append(
          Sample(
            touch: ObjectIdentifier(touch), phase: touch.phase,
            location: touch.location(in: window),
            timestamp: touch.timestamp, view: touch.view))
      }
      observe(samples, in: window)
    }

    func observe(_ samples: [Sample], in window: UIWindow) {
      guard isEnabled, !samples.isEmpty else { return }
      if PathSecureScreen.isSecure(window) {
        // Fingers already down stay ignored until they lift.
        pointers.removeAll()
        nextPointerID = 0
        return
      }
      var didRecord = false
      for sample in samples where record(sample) {
        didRecord = true
      }
      if didRecord {
        onTouch()
        if buffer.count >= Self.handOffThreshold { flush() }
      }
    }

    /// Hands buffered records to the pipeline.
    func flush() {
      guard !buffer.isEmpty else { return }
      let records = buffer
      buffer.removeAll(keepingCapacity: true)
      handOff(records)
    }

    func reset() {
      buffer.removeAll()
      pointers.removeAll()
      nextPointerID = 0
    }

    private func record(_ sample: Sample) -> Bool {
      let key = sample.touch
      let phase: ReplayTouch.Phase
      switch sample.phase {
      case .began: phase = .down
      case .moved: phase = .move
      case .ended: phase = .up
      case .cancelled: phase = .cancel
      default: return false
      }
      var pointer = pointers[key]
      if pointer == nil {
        guard phase == .down, !PathSecureScreen.isInsideMaskedView(sample.view) else {
          return false
        }
        pointer = (nextPointerID, 0)
        nextPointerID &+= 1
      }
      guard var current = pointer else { return false }
      if phase == .move {
        guard sample.timestamp - current.lastMove >= Self.moveInterval else { return false }
        current.lastMove = sample.timestamp
      } else if phase == .down {
        current.lastMove = sample.timestamp
      }
      if phase == .up || phase == .cancel {
        pointers[key] = nil
        if pointers.isEmpty { nextPointerID = 0 }
      } else {
        pointers[key] = current
      }
      guard buffer.count < Self.maxBuffered else { return false }
      buffer.append(
        ReplayRecord(
          timestampMs: ReplayPipeline.milliseconds(now()),
          kind: .touch(
            ReplayTouch(
              phase: phase, x: Float(sample.location.x), y: Float(sample.location.y),
              pointerID: current.id))))
      return true
    }
  }
#endif
