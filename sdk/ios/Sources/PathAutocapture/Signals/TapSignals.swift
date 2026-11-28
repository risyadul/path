/// Frustration signals, reported as string properties on autocapture events because the event
/// schema only allows string property values.
enum TapSignals {
  static let rageTap = "$rage_tap"
  static let rageTapCount = "$rage_tap_count"
  static let deadTap = "$dead_tap"

  static func properties(rageCount: Int, isDead: Bool) -> [String: String] {
    var properties: [String: String] = [:]
    if rageCount >= RageTapDetector.threshold {
      properties[rageTap] = "true"
      properties[rageTapCount] = String(rageCount)
    }
    if isDead {
      properties[deadTap] = "true"
    }
    return properties
  }
}

/// Detects rage taps: at least three taps within one second and 30 points of each other.
///
/// Each tap is counted together with the earlier taps from the last second that landed within
/// 30 points of it. Memory is bounded to the last 16 taps.
struct RageTapDetector {
  static let threshold = 3
  static let window = 1.0
  static let radius = 30.0
  static let capacity = 16

  private struct Tap {
    var time: Double
    var x: Double
    var y: Double
  }

  private var taps: [Tap] = []

  /// Records a tap and returns how many taps, including this one, belong to its burst.
  /// `time` is in seconds from any monotonic clock.
  mutating func register(time: Double, x: Double, y: Double) -> Int {
    taps.removeAll { time - $0.time > Self.window || $0.time > time }
    let radiusSquared = Self.radius * Self.radius
    let nearby = taps.reduce(0) { count, tap in
      let dx = tap.x - x
      let dy = tap.y - y
      return dx * dx + dy * dy <= radiusSquared ? count + 1 : count
    }
    if taps.count == Self.capacity {
      taps.removeFirst()
    }
    taps.append(Tap(time: time, x: x, y: y))
    return nearby + 1
  }
}
