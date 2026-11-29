#if canImport(UIKit)
  import PathAutocapture
  import PathCore
  import SwiftUI
  import Testing
  import UIKit

  @testable import PathReplay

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

    @Test(
      .enabled(
        if: UIKitFixtures.hasApplication,
        "SwiftUI renders no content layers without a host app (simctl spawn xctest)"))
    func masksSwiftUITextAndImagesUnlessUnmasked() throws {
      let (window, _) = UIKitFixtures.window()
      let hosting = UIHostingController(
        rootView: VStack(spacing: 20) {
          Text("Secret balance 12.000.000").font(.title).frame(width: 300, height: 40)
          Text("Public heading").font(.title).frame(width: 300, height: 40).pathReplayUnmask()
          Image(uiImage: UIKitFixtures.photo(size: CGSize(width: 60, height: 60)))
            .frame(width: 60, height: 60)
          Color.blue.frame(width: 300, height: 40).pathMask()
        }.frame(width: 393, height: 600, alignment: .top))
      window.rootViewController = hosting
      window.layoutIfNeeded()
      hosting.view.layoutIfNeeded()
      CATransaction.flush()

      let masks = masks(hosting.view, in: window)
      let covered = { (rect: CGRect) in masks.contains { $0.intersects(rect) } }
      // Row frames from the VStack layout: 40 pt rows with 20 pt spacing, centred.
      let x = (393 - 300) / 2.0
      let top = try #require(hosting.view.safeAreaInsets.top as CGFloat?)
      let secret = CGRect(x: x, y: top, width: 300, height: 40).insetBy(dx: 40, dy: 10)
      let heading = CGRect(x: x, y: top + 60, width: 300, height: 40).insetBy(dx: 40, dy: 10)
      let image = CGRect(x: (393 - 60) / 2.0, y: top + 120, width: 60, height: 60).insetBy(
        dx: 10, dy: 10)
      let colour = CGRect(x: x, y: top + 200, width: 300, height: 40).insetBy(dx: 10, dy: 10)
      #expect(covered(secret), "masks: \(masks)")
      #expect(!covered(heading), "masks: \(masks)")
      #expect(covered(image), "masks: \(masks)")
      #expect(covered(colour), "masks: \(masks)")
    }
  }
#endif
