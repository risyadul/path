import Testing

@testable import PathAutocapture

struct TapSignalsTests {
  @Test func threeTapsWithinOneSecondAndThirtyPointsAreRage() {
    var detector = RageTapDetector()
    #expect(detector.register(time: 0, x: 100, y: 100) == 1)
    #expect(detector.register(time: 0.3, x: 110, y: 105) == 2)
    #expect(detector.register(time: 0.6, x: 95, y: 120) == 3)
    #expect(detector.register(time: 0.9, x: 100, y: 100) == 4)
  }

  @Test func tapsFartherApartInTimeOrSpaceAreNotRage() {
    var detector = RageTapDetector()
    _ = detector.register(time: 0, x: 0, y: 0)
    _ = detector.register(time: 0.5, x: 0, y: 0)
    #expect(detector.register(time: 1.4, x: 0, y: 0) == 2)  // the first tap left the window
    #expect(detector.register(time: 1.45, x: 31, y: 0) == 1)  // outside the radius
  }

  @Test func memoryIsBounded() {
    var detector = RageTapDetector()
    for step in 0..<100 {
      _ = detector.register(time: Double(step) * 0.001, x: 0, y: 0)
    }
    #expect(detector.register(time: 0.1, x: 0, y: 0) == RageTapDetector.capacity + 1)
  }

  /// Both signals are always sent as "true"/"false" strings, like Android.
  @Test func signalsAreStringProperties() {
    #expect(
      TapSignals.properties(isRage: false, isDead: false)
        == ["$rage_tap": "false", "$dead_tap": "false"])
    #expect(
      TapSignals.properties(isRage: true, isDead: true)
        == ["$rage_tap": "true", "$dead_tap": "true"])
  }
}
