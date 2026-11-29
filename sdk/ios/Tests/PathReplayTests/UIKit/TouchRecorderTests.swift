#if canImport(UIKit)
  import PathAutocapture
  import PathCore
  import Testing
  import UIKit

  @testable import PathReplay

  @MainActor
  @Suite("Replay touch trail (UIKit)")
  struct TouchRecorderTests {
    private final class Sink {
      var records: [ReplayRecord] = []
    }

    private let window: UIWindow
    private let root: UIViewController
    private let sink = Sink()
    private let recorder = TouchRecorder()

    init() {
      window = UIWindow(frame: CGRect(x: 0, y: 0, width: 393, height: 852))
      root = UIViewController()
      window.rootViewController = root
      window.isHidden = false
      recorder.window = window
      recorder.isEnabled = true
      recorder.handOff = { [sink] in sink.records.append(contentsOf: $0) }
    }

    private func tap(_ touch: Int, on view: UIView?, at point: CGPoint = CGPoint(x: 20, y: 20)) {
      let id = ObjectIdentifier(Self.tokens[touch])
      for phase in [UITouch.Phase.began, .ended] {
        recorder.observe(
          [
            TouchRecorder.Sample(touch: id, phase: phase, location: point, timestamp: 1, view: view)
          ],
          in: window)
      }
      recorder.flush()
    }

    private static let tokens = (0..<4).map { _ in NSObject() }

    @Test func recordsTouchesOnAPlainScreen() {
      tap(0, on: root.view)
      #expect(sink.records.count == 2)
    }

    @Test func recordsNoTouchesWhileTheScreenIsSecure() {
      root.view.pathMasked = true
      tap(0, on: root.view)
      window.pathMasked = true
      root.view.pathMasked = false
      tap(1, on: root.view)
      #expect(sink.records.isEmpty)

      window.pathMasked = false
      tap(2, on: root.view)
      #expect(sink.records.count == 2)
    }

    @Test func recordsNoTouchesOnMaskedViews() {
      let keypad = UIView(frame: CGRect(x: 0, y: 400, width: 393, height: 300))
      keypad.pathMasked = true
      let key = UIButton(frame: CGRect(x: 10, y: 10, width: 80, height: 60))
      keypad.addSubview(key)
      let tagged = UIView(frame: CGRect(x: 0, y: 100, width: 100, height: 40))
      tagged.accessibilityIdentifier = "pin.path-mask"
      let password = UITextField(frame: CGRect(x: 0, y: 200, width: 200, height: 40))
      password.isSecureTextEntry = true
      [keypad, tagged, password].forEach(root.view.addSubview)

      tap(0, on: key)
      tap(1, on: tagged)
      tap(2, on: password)
      #expect(sink.records.isEmpty)
    }

    @Test func aScreenTurningSecureMidGestureDropsTheRestOfIt() {
      let id = ObjectIdentifier(Self.tokens[3])
      let point = CGPoint(x: 20, y: 20)
      recorder.observe(
        [.init(touch: id, phase: .began, location: point, timestamp: 1, view: root.view)],
        in: window)
      root.view.pathMasked = true
      recorder.observe(
        [.init(touch: id, phase: .moved, location: point, timestamp: 2, view: root.view)],
        in: window)
      root.view.pathMasked = false
      recorder.observe(
        [.init(touch: id, phase: .ended, location: point, timestamp: 3, view: root.view)],
        in: window)
      recorder.flush()
      #expect(sink.records.count == 1)  // only the down before the screen turned secure
    }
  }
#endif
