#if canImport(UIKit)
  import PathCore
  import Testing
  import UIKit

  @testable import PathAutocapture

  @MainActor
  struct TapObserverTests {
    let fixture = ViewFixture()
    let environment = TestEnvironment()
    let button: UIButton
    let observer: TapObserver
    private let touch = NSObject()

    init() {
      button = fixture.add(
        UIButton(type: .system), frame: CGRect(x: 0, y: 0, width: 200, height: 60))
      button.setTitle("Buy", for: .normal)
      observer = TapObserver(environment: environment.make())
      observer.isEnabled = true
    }

    private func touch(
      _ phase: TapObserver.Phase, at time: TimeInterval, offset: CGFloat = 0, view: UIView? = nil
    ) {
      var point = fixture.center(of: button)
      point.x += offset
      observer.handle(
        .init(
          touch: ObjectIdentifier(touch), phase: phase, point: point, time: time,
          view: view ?? button))
    }

    private func tap(at time: TimeInterval, offset: CGFloat = 0) {
      touch(.began, at: time, offset: offset)
      touch(.ended, at: time + 0.08, offset: offset)
    }

    @Test func aShortStillTouchIsATap() throws {
      tap(at: 10)

      let event = try #require(environment.recorder.autocaptures.first)
      #expect(environment.recorder.autocaptures.count == 1)
      #expect(event.element?.nodes.first?.text == "Buy")
      #expect(event.element?.interaction == .tap)
      #expect(event.properties == ["$rage_tap": "false", "$dead_tap": "false"])
    }

    @Test func aStillHoldOfHalfASecondIsALongPress() throws {
      touch(.began, at: 2)
      touch(.ended, at: 2.6)
      touch(.began, at: 3)
      touch(.ended, at: 3.5)

      let events = environment.recorder.autocaptures
      #expect(events.map(\.element?.interaction) == [.longPress, .longPress])
      #expect(events.first?.element?.nodes.first?.text == "Buy")
      #expect(events.first?.properties == ["$rage_tap": "false", "$dead_tap": "false"])
    }

    @Test func longPressesAreNeverRageTaps() {
      for start in [1.0, 1.1, 1.2] {
        touch(.began, at: start)
        touch(.ended, at: start + 0.6)
      }
      tap(at: 2)
      let properties = environment.recorder.autocaptures.map(\.properties)
      #expect(properties.count == 4)
      #expect(properties.allSatisfy { $0["$rage_tap"] == "false" })
    }

    @Test func aLongPressOnALongPressRecognizerIsNotDead() {
      let card = fixture.add(UIView(), frame: CGRect(x: 0, y: 300, width: 100, height: 40))
      card.addGestureRecognizer(UILongPressGestureRecognizer())
      touch(.began, at: 1, view: card)
      touch(.ended, at: 1.1, view: card)
      touch(.began, at: 2, view: card)
      touch(.ended, at: 2.7, view: card)
      let events = environment.recorder.autocaptures
      #expect(events.map(\.element?.interaction) == [.tap, .longPress])
      #expect(events.map { $0.properties["$dead_tap"] } == ["true", "false"])
    }

    @Test func dragsAndCancelledTouchesAreNotTaps() {
      touch(.began, at: 1)
      touch(.ended, at: 1.1, offset: 11)  // moved too far
      touch(.began, at: 2)
      touch(.ended, at: 2.8, offset: -11)  // a long drag
      touch(.began, at: 3)
      touch(.cancelled, at: 3.05)  // a scroll view took over
      touch(.ended, at: 3.1)
      touch(.ended, at: 4)  // no matching begin
      #expect(environment.recorder.commands.isEmpty)
    }

    @Test func threeQuickTapsInOnePlaceAreRageTaps() {
      tap(at: 1)
      tap(at: 1.3, offset: 5)
      tap(at: 1.6, offset: -5)

      let properties = environment.recorder.autocaptures.map(\.properties)
      #expect(properties.count == 3)
      #expect(
        properties[0] == ["$rage_tap": "false", "$dead_tap": "false"]
          && properties[1] == ["$rage_tap": "false", "$dead_tap": "false"])
      #expect(properties[2] == ["$rage_tap": "true", "$dead_tap": "false"])
    }

    @Test func tapsOnPlainViewsAreDeadTaps() {
      let label = fixture.add(UILabel(), frame: CGRect(x: 0, y: 300, width: 100, height: 40))
      touch(.began, at: 1, view: label)
      touch(.ended, at: 1.1, view: label)
      #expect(
        environment.recorder.autocaptures.first?.properties == [
          "$rage_tap": "false", "$dead_tap": "true",
        ])
    }

    @Test func nothingIsCapturedAfterTheKillSwitchTripsOrWhenDisabled() {
      environment.isTripped = true
      tap(at: 1)
      environment.isTripped = false
      observer.isEnabled = false
      tap(at: 2)
      #expect(environment.recorder.commands.isEmpty)
    }

    @Test func tapsAreSkippedNotDegradedWhileTheRollingBudgetIsUsedUp() {
      let observer = TapObserver(environment: environment.make(maxRollingPercent: 0.001))
      observer.isEnabled = true
      let clock = environment.clock
      // Use up the 10 µs rolling allowance with one long measured interval.
      _ = observer.environment.budget.measure(maxCallNanoseconds: .max) {
        clock.nanoseconds += 1_000_000
      }
      for time in [1.0, 2.0] {
        observer.handle(
          .init(
            touch: ObjectIdentifier(touch), phase: .began, point: .zero, time: time, view: button))
        observer.handle(
          .init(
            touch: ObjectIdentifier(touch), phase: .ended, point: .zero, time: time + 0.05,
            view: button))
      }
      #expect(observer.skippedTaps == 2)
      #expect(environment.recorder.commands.isEmpty)

      clock.nanoseconds += 2_000_000_000  // the window moved on
      observer.handle(
        .init(touch: ObjectIdentifier(touch), phase: .began, point: .zero, time: 5, view: button))
      observer.handle(
        .init(touch: ObjectIdentifier(touch), phase: .ended, point: .zero, time: 5.05, view: button)
      )
      #expect(environment.recorder.autocaptures.count == 1)
    }

    /// PLAN §3.2 rule 2: at most 0.5 ms of main-thread time per tap, measured with the SDK's
    /// own budget timer on a 30-level hierarchy.
    @Test func aDeepTapStaysWithinHalfAMillisecond() {
      let observer = TapObserver(environment: environment.make(realClock: true))
      observer.isEnabled = true
      var parent: UIView = fixture.add(
        UIView(), frame: CGRect(x: 0, y: 400, width: 300, height: 100))
      for level in 0..<30 {
        let child = level.isMultiple(of: 3) ? UILabel() : UIView()
        (child as? UILabel)?.text = "Level \(level)"
        child.frame = parent.bounds
        child.accessibilityIdentifier = "level-\(level)"
        for _ in 0..<5 { parent.addSubview(UIView()) }  // siblings for the index lookup
        parent.addSubview(child)
        parent = child
      }
      let target = UIButton(type: .system)
      target.frame = parent.bounds
      target.setTitle("Deep", for: .normal)
      parent.addSubview(target)

      var elapsed: [UInt64] = []
      for round in 0..<40 {
        let time = Double(round) * 2  // far apart, so no rage taps
        observer.handle(
          .init(
            touch: ObjectIdentifier(touch), phase: .began, point: fixture.center(of: target),
            time: time, view: target))
        observer.handle(
          .init(
            touch: ObjectIdentifier(touch), phase: .ended, point: fixture.center(of: target),
            time: time + 0.05, view: target))
        if let report = observer.lastReport { elapsed.append(report.elapsedNanoseconds) }
      }
      let sorted = elapsed.dropFirst(5).sorted()  // the first taps fill the class-name cache
      let p95 = sorted[Int(Double(sorted.count - 1) * 0.95)]
      #expect(elapsed.count == 40)
      #expect(p95 <= TapObserver.maxCallNanoseconds, "p95 \(p95) ns")
    }
  }
#endif
