#if canImport(UIKit)
  import PathAutocapture
  import PathCore
  import AVFoundation
  import SwiftUI
  import WebKit
  import Testing
  import UIKit

  @testable import PathReplay

  private final class PlayerView: UIView {
    override class var layerClass: AnyClass { AVPlayerLayer.self }
  }

  /// An app view that draws its own content, such as a chart with amounts.
  private final class ChartView: UIView {
    override func draw(_ rect: CGRect) {
      ("Rp 1.250.000" as NSString).draw(at: .zero, withAttributes: nil)
    }
  }

  private final class ChartSubclass: UIView {}

  private final class DerivedChartView: UIView {
    override func draw(_ rect: CGRect) {}
  }

  private final class CaptionView: UIView {
    override class var layerClass: AnyClass { CATextLayer.self }
  }

  @MainActor
  @Suite("Replay hierarchy masking (UIKit)")
  struct HierarchyScannerTests {
    private func masks(_ root: UIView, in window: UIWindow, rules: MaskRuleSet = .empty) -> [CGRect]
    {
      UIKitFixtures.scanner(rules: rules).scan(window).masks
    }

    private func isMasked(_ view: UIView, _ masks: [CGRect], in window: UIWindow) -> Bool {
      let rect = view.convert(view.bounds, to: window)
      return masks.contains { $0.contains(rect.insetBy(dx: 0.5, dy: 0.5)) }
    }

    @Test func masksSensitiveViewsByDefault() {
      let (window, root) = UIKitFixtures.window()
      let label = UIKitFixtures.label(
        "Rp 1.250.000", frame: CGRect(x: 10, y: 100, width: 200, height: 20))
      let empty = UIKitFixtures.label("", frame: CGRect(x: 10, y: 130, width: 200, height: 20))
      let field = UITextField(frame: CGRect(x: 10, y: 160, width: 200, height: 30))
      let textView = UITextView(frame: CGRect(x: 10, y: 200, width: 200, height: 60))
      let photo = UIImageView(image: UIKitFixtures.photo())
      photo.frame = CGRect(x: 10, y: 270, width: 40, height: 40)
      let symbol = UIImageView(image: UIImage(systemName: "star"))
      symbol.frame = CGRect(x: 60, y: 270, width: 20, height: 20)
      let plain = UIView(frame: CGRect(x: 10, y: 320, width: 100, height: 100))
      plain.backgroundColor = .blue
      [label, empty, field, textView, photo, symbol, plain].forEach(root.addSubview)

      let masks = masks(root, in: window)
      #expect(isMasked(label, masks, in: window))
      #expect(isMasked(field, masks, in: window))
      #expect(isMasked(textView, masks, in: window))
      #expect(isMasked(photo, masks, in: window))
      #expect(!isMasked(empty, masks, in: window))
      #expect(!isMasked(symbol, masks, in: window))
      #expect(!isMasked(plain, masks, in: window))
    }

    @Test func secureEntryIsNeverUnmasked() {
      let (window, root) = UIKitFixtures.window()
      let container = UIView(frame: CGRect(x: 0, y: 100, width: 393, height: 300))
      container.pathUnmasked = true
      let password = UITextField(frame: CGRect(x: 10, y: 10, width: 200, height: 30))
      password.isSecureTextEntry = true
      password.pathUnmasked = true
      let otp = UITextField(frame: CGRect(x: 10, y: 50, width: 200, height: 30))
      otp.textContentType = .oneTimeCode
      otp.pathUnmasked = true
      let email = UITextField(frame: CGRect(x: 10, y: 90, width: 200, height: 30))
      let title = UIKitFixtures.label(
        "Welcome back", frame: CGRect(x: 10, y: 130, width: 200, height: 20))
      [password, otp, email, title].forEach(container.addSubview)
      root.addSubview(container)

      let rules = UIKitFixtures.rules(#"[{"match":{"class":"UITextField"},"action":"unmask"}]"#)
      let masks = masks(root, in: window, rules: rules)
      #expect(isMasked(password, masks, in: window))
      #expect(isMasked(otp, masks, in: window))
      // The remote unmask rule names text fields directly, so the plain one is shown…
      #expect(!isMasked(email, masks, in: window))
      // …and the unmasked container shows its label.
      #expect(!isMasked(title, masks, in: window))

      // Without the rule, an unmasked container does not unmask inputs.
      #expect(isMasked(email, self.masks(root, in: window), in: window))
    }

    @Test func maskedContainerCoversItsSubtree() {
      let (window, root) = UIKitFixtures.window()
      let card = UIView(frame: CGRect(x: 20, y: 100, width: 300, height: 200))
      card.pathMasked = true
      let inner = UIView(frame: CGRect(x: 10, y: 10, width: 50, height: 50))
      inner.pathUnmasked = true  // a masked ancestor wins: its rectangle covers the child
      card.addSubview(inner)
      root.addSubview(card)
      let tagged = UIView(frame: CGRect(x: 20, y: 400, width: 100, height: 40))
      tagged.accessibilityIdentifier = "balance.path-mask"
      root.addSubview(tagged)

      let masks = masks(root, in: window)
      #expect(masks.contains(CGRect(x: 20, y: 100, width: 300, height: 200)))
      #expect(isMasked(tagged, masks, in: window))
      #expect(masks.count == 2)
    }

    @Test func unmaskedLabelIsShown() {
      let (window, root) = UIKitFixtures.window()
      let label = UIKitFixtures.label(
        "Order summary", frame: CGRect(x: 10, y: 100, width: 200, height: 20))
      label.pathUnmasked = true
      root.addSubview(label)
      #expect(masks(root, in: window).isEmpty)
    }

    @Test func skipsHiddenViewsAndClipsToScrollViews() {
      let (window, root) = UIKitFixtures.window()
      let hidden = UIKitFixtures.label("Hidden", frame: CGRect(x: 0, y: 0, width: 100, height: 20))
      hidden.isHidden = true
      let transparent = UIKitFixtures.label(
        "Clear", frame: CGRect(x: 0, y: 30, width: 100, height: 20))
      transparent.alpha = 0
      let scroll = UIScrollView(frame: CGRect(x: 0, y: 200, width: 393, height: 100))
      let label = UIKitFixtures.label(
        "Partly visible", frame: CGRect(x: 0, y: 80, width: 200, height: 40))
      scroll.addSubview(label)
      [hidden, transparent, scroll].forEach(root.addSubview)

      let masks = masks(root, in: window)
      #expect(masks == [CGRect(x: 0, y: 280, width: 200, height: 20)])
    }

    @Test func appliesRemoteRules() {
      let (window, root) = UIKitFixtures.window()
      let total = UIKitFixtures.label("Total", frame: CGRect(x: 10, y: 100, width: 100, height: 20))
      total.pathId = "order-total"
      let banner = UIView(frame: CGRect(x: 10, y: 140, width: 300, height: 60))
      banner.pathId = "promo"
      let other = UIKitFixtures.label("Name", frame: CGRect(x: 10, y: 220, width: 100, height: 20))
      [total, banner, other].forEach(root.addSubview)

      let rules = UIKitFixtures.rules(
        #"""
        [{"match":{"path_id":"order-total"},"action":"unmask"},
         {"match":{"path_id":"promo","class":"UIView"},"action":"mask"}]
        """#)
      let masks = masks(root, in: window, rules: rules)
      #expect(!isMasked(total, masks, in: window))
      #expect(isMasked(banner, masks, in: window))
      #expect(isMasked(other, masks, in: window))
    }

    @Test func appliesSelectorRules() {
      let (window, root) = UIKitFixtures.window()
      let row = UIView(frame: CGRect(x: 0, y: 100, width: 393, height: 44))
      row.accessibilityIdentifier = "row"
      let first = UIKitFixtures.label("A", frame: CGRect(x: 0, y: 0, width: 100, height: 20))
      let second = UIKitFixtures.label("B", frame: CGRect(x: 0, y: 22, width: 100, height: 20))
      row.addSubview(first)
      row.addSubview(second)
      root.addSubview(row)
      let rules = UIKitFixtures.rules(
        #"[{"match":{"selector":"UIView#row>UILabel:eq(1)"},"action":"unmask"}]"#)
      let masks = masks(root, in: window, rules: rules)
      #expect(isMasked(first, masks, in: window))
      #expect(!isMasked(second, masks, in: window))
    }

    // MARK: Animations

    /// The frame shows the presentation state, so model frames cannot place masks while
    /// anything moves (a navigation push, a sheet, the keyboard).
    private static func animate(_ layer: CALayer, _ keyPath: String, from: Any, to: Any) {
      let animation = CABasicAnimation(keyPath: keyPath)
      animation.fromValue = from
      animation.toValue = to
      animation.duration = 30
      layer.add(animation, forKey: "test.\(keyPath)")
    }

    @Test func runningAnimationStopsThePass() {
      let (window, root) = UIKitFixtures.window()
      let incoming = UIView(frame: root.bounds)
      let label = UIKitFixtures.label(
        "Rp 1.250.000", frame: CGRect(x: 10, y: 100, width: 200, height: 20))
      incoming.addSubview(label)
      root.addSubview(incoming)
      let scanner = UIKitFixtures.scanner()
      #expect(!scanner.scan(window).isAnimating)

      Self.animate(
        incoming.layer, "position", from: CGPoint(x: 590, y: 426), to: CGPoint(x: 196, y: 426))
      let result = scanner.scan(window)
      #expect(result.isAnimating)

      incoming.layer.removeAllAnimations()
      #expect(!scanner.scan(window).isAnimating)
    }

    @Test func fadingOutViewStopsThePass() {
      // Its model alpha is already 0, but the frame still shows it.
      let (window, root) = UIKitFixtures.window()
      let label = UIKitFixtures.label(
        "Outgoing", frame: CGRect(x: 10, y: 100, width: 200, height: 20))
      root.addSubview(label)
      label.alpha = 0
      Self.animate(label.layer, "opacity", from: 1, to: 0)
      #expect(UIKitFixtures.scanner().scan(window).isAnimating)
    }

    @Test func animationOfAMaskedViewStopsThePass() {
      let (window, root) = UIKitFixtures.window()
      let card = UIView(frame: CGRect(x: 20, y: 100, width: 300, height: 200))
      card.pathMasked = true
      root.addSubview(card)
      Self.animate(
        card.layer, "position", from: CGPoint(x: 170, y: 900), to: CGPoint(x: 170, y: 200))
      #expect(UIKitFixtures.scanner().scan(window).isAnimating)
    }

    @Test func animationOfTheWindowOrRootStopsThePass() {
      let (window, root) = UIKitFixtures.window()
      root.addSubview(
        UIKitFixtures.label("Text", frame: CGRect(x: 10, y: 100, width: 100, height: 20)))
      Self.animate(window.layer, "transform.scale", from: 0.9, to: 1)
      #expect(UIKitFixtures.scanner().scan(window).isAnimating)
      window.layer.removeAllAnimations()
      Self.animate(root.layer, "bounds.origin.y", from: 0, to: 100)
      #expect(UIKitFixtures.scanner().scan(window).isAnimating)
    }

    @Test func uiViewAnimationStopsThePass() {
      let (window, root) = UIKitFixtures.window()
      let sheet = UIView(frame: CGRect(x: 0, y: 852, width: 393, height: 400))
      sheet.addSubview(
        UIKitFixtures.label("Card 4111", frame: CGRect(x: 10, y: 10, width: 200, height: 20)))
      root.addSubview(sheet)
      UIView.animate(withDuration: 30) { sheet.frame.origin.y = 452 }
      #expect(UIKitFixtures.scanner().scan(window).isAnimating)
    }

    /// Runs only where the render server keeps presentation copies (a host app).
    @Test func masksFollowPresentationFrames() throws {
      let (window, root) = UIKitFixtures.window()
      let label = UIKitFixtures.label(
        "Secret", frame: CGRect(x: 10, y: 100, width: 200, height: 20))
      root.addSubview(label)
      CATransaction.flush()
      guard label.layer.presentation() != nil else {
        print("PATH_REPLAY_SKIP masksFollowPresentationFrames: no presentation layers")
        return
      }
      // Moved in the model but not committed yet: the frame still shows the old position.
      label.frame.origin.y = 400
      let masks = UIKitFixtures.scanner().scan(window).masks
      #expect(masks.contains { $0.contains(CGRect(x: 10.5, y: 100.5, width: 199, height: 19)) })
    }

    @Test func maskAllFallbackMasksTheWindow() {
      let (window, root) = UIKitFixtures.window()
      root.addSubview(UIView(frame: CGRect(x: 0, y: 0, width: 10, height: 10)))
      let rules = UIKitFixtures.rules(#"[{"match":{"xpath":"//*"},"action":"mask"}]"#)
      #expect(rules.fallbackCount == 1)
      #expect(masks(root, in: window, rules: rules) == [window.bounds])
    }

    // MARK: Opaque content

    @Test func webViewIsShownOnlyWhenUnmaskedItself() {
      let (window, root) = UIKitFixtures.window()
      let container = UIView(frame: CGRect(x: 0, y: 100, width: 393, height: 600))
      container.pathUnmasked = true
      let form = WKWebView(frame: CGRect(x: 0, y: 0, width: 393, height: 300))
      let heading = UIKitFixtures.label(
        "Checkout", frame: CGRect(x: 0, y: 320, width: 200, height: 20))
      container.addSubview(form)
      container.addSubview(heading)
      root.addSubview(container)

      var masks = masks(root, in: window)
      #expect(isMasked(form, masks, in: window))
      #expect(!isMasked(heading, masks, in: window))

      let rules = UIKitFixtures.rules(
        #"[{"match":{"selector":"UIView>UIView"},"action":"unmask"}]"#)
      masks = self.masks(root, in: window, rules: rules)
      #expect(isMasked(form, masks, in: window), "a rule matching the container is inherited")

      form.pathUnmasked = true
      #expect(!isMasked(form, self.masks(root, in: window), in: window))
    }

    @Test func swiftUIRootIsMaskedWholeUnderAnUnmaskedContainer() {
      let (window, root) = UIKitFixtures.window()
      let container = UIView(frame: root.bounds)
      container.pathUnmasked = true
      root.addSubview(container)
      let hosting = UIHostingController(
        rootView: VStack {
          Text("Balance 12.000.000")
          SecureField("PIN", text: .constant("1234"))
        })
      hosting.view.frame = CGRect(x: 0, y: 100, width: 393, height: 400)
      container.addSubview(hosting.view)
      hosting.view.layoutIfNeeded()

      let masks = masks(root, in: window)
      #expect(isMasked(hosting.view, masks, in: window), "masks: \(masks)")

      hosting.view.pathUnmasked = true
      #expect(!isMasked(hosting.view, self.masks(root, in: window), in: window))
    }

    @Test func swiftUIRootIsMaskedWholeByDefault() {
      let (window, _) = UIKitFixtures.window()
      let hosting = UIHostingController(
        rootView: VStack(spacing: 20) {
          Text("Public heading").pathReplayUnmask()
          Text("Secret balance 12.000.000")
        })
      window.rootViewController = hosting
      window.layoutIfNeeded()
      hosting.view.layoutIfNeeded()
      // An unmask inside the root does not reveal anything until per-layer masking is proven.
      let masks = masks(hosting.view, in: window)
      #expect(masks == [window.convert(hosting.view.bounds, from: hosting.view)])
    }

    @Test func pathReplayUnmaskOnTheRootRevealsTheSwiftUIRoot() {
      let (window, _) = UIKitFixtures.window()
      let hosting = UIHostingController(
        rootView: VStack(spacing: 20) {
          Text("Order summary")
          Color.blue.frame(width: 300, height: 40).pathMask()
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .pathReplayUnmask())
      window.rootViewController = hosting
      window.layoutIfNeeded()
      hosting.view.layoutIfNeeded()
      CATransaction.flush()
      let markers = Self.descendants(of: hosting.view).filter { $0.pathUnmasked }
      guard !markers.isEmpty else {
        // SwiftUI creates no representable views without a host app.
        print("PATH_REPLAY_SKIP pathReplayUnmaskOnTheRootRevealsTheSwiftUIRoot: no marker view")
        return
      }
      let masks = masks(hosting.view, in: window)
      #expect(!isMasked(hosting.view, masks, in: window), "masks: \(masks)")
      let masked = Self.descendants(of: hosting.view).filter { $0.pathMasked }
      #expect(!masked.isEmpty)
      for view in masked { #expect(isMasked(view, masks, in: window)) }
    }

    @Test func videoIsShownOnlyWhenUnmaskedItself() {
      let (window, root) = UIKitFixtures.window()
      let container = UIView(frame: root.bounds)
      container.pathUnmasked = true
      root.addSubview(container)
      let player = PlayerView(frame: CGRect(x: 0, y: 100, width: 393, height: 220))
      let host = UIView(frame: CGRect(x: 0, y: 400, width: 393, height: 220))
      let layer = AVPlayerLayer()
      layer.frame = host.bounds
      host.layer.addSublayer(layer)
      container.addSubview(player)
      container.addSubview(host)

      var masks = masks(root, in: window)
      #expect(isMasked(player, masks, in: window))
      #expect(isMasked(host, masks, in: window))

      player.pathUnmasked = true
      host.pathUnmasked = true
      masks = self.masks(root, in: window)
      #expect(!isMasked(player, masks, in: window))
      #expect(!isMasked(host, masks, in: window))
    }

    // MARK: Custom drawing

    @Test func customDrawnAppViewsAreMaskedByDefault() {
      let (window, root) = UIKitFixtures.window()
      let chart = ChartView(frame: CGRect(x: 10, y: 100, width: 300, height: 100))
      let derived = DerivedChartView(frame: CGRect(x: 10, y: 220, width: 300, height: 40))
      let plain = ChartSubclass(frame: CGRect(x: 10, y: 280, width: 300, height: 40))
      let toggle = UISwitch(frame: CGRect(x: 10, y: 340, width: 51, height: 31))
      let progress = UIProgressView(frame: CGRect(x: 10, y: 390, width: 300, height: 4))
      let slider = UISlider(frame: CGRect(x: 10, y: 410, width: 300, height: 30))
      [chart, derived, plain, toggle, progress, slider].forEach(root.addSubview)
      root.layoutIfNeeded()

      var masks = masks(root, in: window)
      #expect(isMasked(chart, masks, in: window))
      #expect(isMasked(derived, masks, in: window))
      #expect(!isMasked(plain, masks, in: window))
      // OS framework classes are not custom-drawn app views (their image views follow the
      // image rules).
      let traits = UIKitFixtures.scanner().traits
      for view in [toggle, progress, slider] + [toggle, progress, slider].flatMap(Self.descendants)
      {
        #expect(traits.traits(for: view).kind != .customDrawn, "\(type(of: view))")
      }

      chart.pathUnmasked = true
      masks = self.masks(root, in: window)
      #expect(!isMasked(chart, masks, in: window))
    }

    @Test func textLayersAreMaskedByDefault() {
      let (window, root) = UIKitFixtures.window()
      let host = UIView(frame: CGRect(x: 10, y: 100, width: 300, height: 100))
      let text = CATextLayer()
      text.string = "Jane Doe"
      text.frame = CGRect(x: 10, y: 10, width: 200, height: 30)
      let nested = CALayer()
      nested.frame = CGRect(x: 0, y: 50, width: 300, height: 50)
      let deep = CATextLayer()
      deep.string = "4111 1111"
      deep.frame = CGRect(x: 0, y: 0, width: 100, height: 20)
      nested.addSublayer(deep)
      host.layer.addSublayer(text)
      host.layer.addSublayer(nested)
      let caption = CaptionView(frame: CGRect(x: 10, y: 300, width: 300, height: 30))
      (caption.layer as? CATextLayer)?.string = "Account 1234"
      let empty = CaptionView(frame: CGRect(x: 10, y: 340, width: 300, height: 30))
      [host, caption, empty].forEach(root.addSubview)

      var masks = masks(root, in: window)
      #expect(masks.contains(CGRect(x: 20, y: 110, width: 200, height: 30)), "masks: \(masks)")
      #expect(masks.contains(CGRect(x: 10, y: 150, width: 100, height: 20)), "masks: \(masks)")
      #expect(isMasked(caption, masks, in: window))
      #expect(!isMasked(empty, masks, in: window))

      // Text, unlike opaque content, follows an unmasked container.
      root.pathUnmasked = true
      masks = self.masks(root, in: window)
      #expect(masks.isEmpty, "masks: \(masks)")
    }

    private static func descendants(of view: UIView) -> [UIView] {
      view.subviews.flatMap { [$0] + descendants(of: $0) }
    }
  }
#endif
