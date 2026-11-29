#if canImport(UIKit)
  import PathCore
  import UIKit

  @testable import PathReplay

  @MainActor
  enum UIKitFixtures {
    /// `simctl spawn … xctest` runs without a host app: there is no `UIApplication`, so
    /// `drawHierarchy` always fails and SwiftUI never renders its content layers.
    /// `scripts/test-ios-hosted.sh` runs the same tests inside a host app.
    nonisolated static var hasApplication: Bool {
      (UIApplication.self as AnyClass).value(forKey: "sharedApplication") != nil
    }

    /// The production drawer when a host app exists, otherwise `CALayer.render(in:)`, which
    /// renders the same layer tree on the CPU (slower than `drawHierarchy`, so timings measured
    /// with it are conservative).
    static func capturer() -> (FrameCapturer, name: String) {
      if hasApplication { return (FrameCapturer(), "drawHierarchy") }
      let capturer = FrameCapturer { window in
        guard let context = UIGraphicsGetCurrentContext() else { return false }
        window.layer.render(in: context)
        return true
      }
      return (capturer, "layer.render")
    }

    /// With a host app, `drawHierarchy` costs about 20 ms on the simulator, far over the 4 ms
    /// production budget, so tests that need a frame from it allow `simulatorBudget`.
    static let simulatorBudget: UInt64 = 250_000_000

    static func recorder(_ harness: PipelineHarness) -> (ReplayRecorder, drawer: String) {
      let (capturer, name) = capturer()
      let recorder = ReplayRecorder(
        pipeline: harness.pipeline, budget: MainThreadBudget(maxRollingPercent: 100),
        capturer: capturer, notificationCenter: NotificationCenter(),
        captureBudgetNanoseconds: hasApplication
          ? simulatorBudget : ReplayRecorder.maxCaptureNanoseconds)
      return (recorder, name)
    }

    /// Commits the window's layers and gives the render server time to draw them, since
    /// `drawHierarchy(afterScreenUpdates: false)` draws the last frame it rendered. A no-op
    /// without a host app.
    static func commit(_ window: UIWindow) {
      guard hasApplication else { return }
      window.layoutIfNeeded()
      CATransaction.flush()
      usleep(100_000)
    }

    /// Warms the recorder's class cache and the renderer, as a running app would be, so the
    /// next capture is not a cold one.
    static func warmUp(_ recorder: ReplayRecorder, _ window: UIWindow) {
      _ = recorder.scanner.scan(window)
      if let geometry = FrameCapturer.geometry(for: window.bounds),
        let bitmap = recorder.capturer.draw(window, geometry: geometry)
      {
        recorder.capturer.recycle(bitmap)
      }
    }

    static func window(width: CGFloat = 393, height: CGFloat = 852) -> (UIWindow, UIView) {
      let window = UIWindow(frame: CGRect(x: 0, y: 0, width: width, height: height))
      let root = UIViewController()
      root.view.backgroundColor = .white
      window.rootViewController = root
      window.isHidden = false
      window.layoutIfNeeded()
      commit(window)
      return (window, root.view)
    }

    static func label(_ text: String, frame: CGRect) -> UILabel {
      let label = UILabel(frame: frame)
      label.text = text
      label.textColor = .black
      return label
    }

    static func photo(size: CGSize = CGSize(width: 40, height: 40)) -> UIImage {
      UIGraphicsImageRenderer(size: size).image { context in
        UIColor.systemOrange.setFill()
        context.fill(CGRect(origin: .zero, size: size))
      }
    }

    static func scanner(rules: MaskRuleSet = .empty) -> HierarchyScanner {
      let scanner = HierarchyScanner(nowNanoseconds: { DispatchTime.now().uptimeNanoseconds })
      scanner.traits.setRules(rules)
      return scanner
    }

    static func rules(_ masking: String) -> MaskRuleSet {
      let json = #"{"replay":{"enabled":true},"masking_rules":"# + masking + "}"
      return MaskRuleSet(config: RemoteConfigParser.parse(Data(json.utf8))!)
    }

    /// A feed-like screen: rows of avatar, title, subtitle, price and button inside nested
    /// containers, in a scroll view. About 20 views per row.
    static func heavyHierarchy(rows: Int, in root: UIView) -> Int {
      let scroll = UIScrollView(frame: root.bounds)
      root.addSubview(scroll)
      var count = 1
      for row in 0..<rows {
        let card = UIView(
          frame: CGRect(x: 8, y: CGFloat(row) * 88, width: root.bounds.width - 16, height: 84))
        card.layer.cornerRadius = 8
        card.backgroundColor = .secondarySystemBackground
        scroll.addSubview(card)
        count += 1
        let avatar = UIImageView(image: photo())
        avatar.frame = CGRect(x: 8, y: 8, width: 40, height: 40)
        card.addSubview(avatar)
        let stack = UIView(frame: CGRect(x: 56, y: 8, width: card.bounds.width - 64, height: 68))
        card.addSubview(stack)
        count += 2
        for line in 0..<3 {
          let wrapper = UIView(
            frame: CGRect(x: 0, y: CGFloat(line) * 20, width: stack.bounds.width, height: 20))
          stack.addSubview(wrapper)
          wrapper.addSubview(label("Row \(row) line \(line)", frame: wrapper.bounds))
          let icon = UIImageView(image: UIImage(systemName: "star"))
          icon.frame = CGRect(x: wrapper.bounds.width - 18, y: 2, width: 16, height: 16)
          wrapper.addSubview(icon)
          count += 3
        }
        let button = UIButton(type: .system)
        button.setTitle("Buy", for: .normal)
        button.frame = CGRect(x: card.bounds.width - 60, y: 50, width: 52, height: 28)
        card.addSubview(button)
        button.layoutIfNeeded()
        count += 1 + button.subviews.count
        for badge in 0..<6 {
          let dot = UIView(frame: CGRect(x: 56 + CGFloat(badge) * 10, y: 70, width: 6, height: 6))
          dot.backgroundColor = .systemBlue
          card.addSubview(dot)
          count += 1
        }
      }
      scroll.contentSize = CGSize(width: root.bounds.width, height: CGFloat(rows) * 88)
      root.layoutIfNeeded()
      return count
    }
  }
#endif
