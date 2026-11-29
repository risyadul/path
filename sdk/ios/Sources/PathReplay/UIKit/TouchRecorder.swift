#if canImport(UIKit) && !os(watchOS)
  import UIKit

  /// Turns touches seen by `UIApplication.sendEvent(_:)` into touch records. Only touches in the
  /// recorded window count, never the keyboard's. Moves are coalesced to 10 per second per
  /// finger. Records are buffered on the main thread and handed over in batches.
  @MainActor
  final class TouchRecorder {
    static let moveInterval: TimeInterval = 0.1
    static let maxBuffered = 256
    static let handOffThreshold = 32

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
      var didRecord = false
      for touch in touches where touch.window === window {
        if record(touch, in: window) { didRecord = true }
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

    private func record(_ touch: UITouch, in window: UIWindow) -> Bool {
      let key = ObjectIdentifier(touch)
      let phase: ReplayTouch.Phase
      switch touch.phase {
      case .began: phase = .down
      case .moved: phase = .move
      case .ended: phase = .up
      case .cancelled: phase = .cancel
      default: return false
      }
      var pointer = pointers[key]
      if pointer == nil {
        guard phase == .down else { return false }
        pointer = (nextPointerID, 0)
        nextPointerID &+= 1
      }
      guard var current = pointer else { return false }
      if phase == .move {
        guard touch.timestamp - current.lastMove >= Self.moveInterval else { return false }
        current.lastMove = touch.timestamp
      } else if phase == .down {
        current.lastMove = touch.timestamp
      }
      if phase == .up || phase == .cancel {
        pointers[key] = nil
        if pointers.isEmpty { nextPointerID = 0 }
      } else {
        pointers[key] = current
      }
      guard buffer.count < Self.maxBuffered else { return false }
      let location = touch.location(in: window)
      buffer.append(
        ReplayRecord(
          timestampMs: ReplayPipeline.milliseconds(now()),
          kind: .touch(
            ReplayTouch(
              phase: phase, x: Float(location.x), y: Float(location.y), pointerID: current.id))))
      return true
    }
  }
#endif
