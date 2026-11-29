#if canImport(UIKit)
  import PathCore
  import Testing
  import UIKit

  @testable import PathAutocapture

  @MainActor
  struct ViewCaptureTests {
    let fixture = ViewFixture()

    private func element(_ view: UIView) -> (WireElement, Bool) {
      let result = ViewCapture.capture(hitView: view, windowPoint: fixture.center(of: view))
      return (ElementBuilder.element(from: result.capture), result.isDead)
    }

    @Test func tapOnAButtonLabelIsAttributedToTheButton() throws {
      let button = fixture.add(
        UIButton(type: .system), frame: CGRect(x: 20, y: 30, width: 120, height: 44))
      button.setTitle("Pay now", for: .normal)
      button.accessibilityIdentifier = "pay"
      button.pathId = "checkout.pay"
      button.layoutIfNeeded()
      let label = try #require(button.titleLabel)

      let (element, isDead) = element(label)

      #expect(!isDead)
      #expect(element.selector == "[root]>UIView:eq(1)>UIStackView:eq(0)>UIButton:eq(0)#pay")
      #expect(element.nodes.map(\.className) == ["UIButton", "UIStackView", "UIView", "UIWindow"])
      #expect(element.nodes[0].text == "Pay now")
      #expect(element.nodes[0].resID == "pay")
      #expect(element.pathID == "checkout.pay")
      let expected = button.convert(fixture.center(of: label), from: nil)
      #expect(element.x == ElementBuilder.coordinate(Double(expected.x)))
      #expect(element.y == ElementBuilder.coordinate(Double(expected.y)))
      #expect(element.bounds == WireElement.Bounds(x: 30, y: 130, w: 120, h: 44))
    }

    @Test func textComesOnlyFromLabelsAndButtonsNeverFromInputs() {
      let field = fixture.add(UITextField())
      field.text = "secret@example.com"
      field.accessibilityLabel = "Email"
      let textView = fixture.add(UITextView())
      textView.text = "private note"

      #expect(element(field).0.nodes[0].text == nil)
      #expect(element(field).0.nodes[0].accessibilityLabel == nil)
      #expect(element(textView).0.nodes.allSatisfy { $0.text == nil })
    }

    @Test func maskedContainersHideEverythingInside() {
      let card = fixture.add(UIView())
      card.pathMasked = true
      card.isAccessibilityElement = true
      card.accessibilityLabel = "Card for Jane"
      let button = UIButton(type: .system)
      button.setTitle("Jane Doe", for: .normal)
      card.addSubview(button)

      let nodes = element(button).0.nodes
      #expect(nodes[0].className == "UIButton" && nodes[0].text == nil)
      #expect(nodes[1].accessibilityLabel == nil)
    }

    @Test func maskMarkerInTheIdentifierMasks() {
      let label = fixture.add(UILabel())
      label.text = "Balance 1.000.000"
      label.accessibilityIdentifier = "balance.path-mask"
      label.addGestureRecognizer(UITapGestureRecognizer())

      let node = element(label).0.nodes[0]
      #expect(node.text == nil && node.accessibilityLabel == nil && node.resID == "balance")
    }

    @Test func tapsOnASecureWindowCarryNoTextOnAnyNode() {
      fixture.window.pathMasked = true
      let button = fixture.add(UIButton(type: .system))
      button.setTitle("Pay Rp 1.250.000", for: .normal)
      button.accessibilityLabel = "Pay Rp 1.250.000"
      button.layoutIfNeeded()

      let (element, _) = element(button.titleLabel ?? button)
      #expect(element.nodes.map(\.className).first == "UIButton")
      #expect(element.nodes.allSatisfy { $0.text == nil && $0.accessibilityLabel == nil })
    }

    @Test func tapsOutsideTheMaskedViewOfASecureScreenCarryNoText() {
      // The visible controller's view is masked; the tapped label is outside it (as a
      // navigation bar title would be).
      let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
      let controller = UIViewController()
      window.rootViewController = controller
      window.isHidden = false
      controller.view.pathMasked = true
      let title = UILabel(frame: CGRect(x: 10, y: 50, width: 200, height: 30))
      title.text = "Jane Doe"
      title.isAccessibilityElement = true
      title.accessibilityLabel = "Jane Doe"
      window.addSubview(title)
      #expect(PathSecureScreen.isSecure(window))

      let result = ViewCapture.capture(hitView: title, windowPoint: CGPoint(x: 20, y: 60))
      let nodes = ElementBuilder.element(from: result.capture).nodes
      #expect(nodes.first?.className == "UILabel")
      #expect(nodes.allSatisfy { $0.text == nil && $0.accessibilityLabel == nil })

      controller.view.pathMasked = false
      let shown = ViewCapture.capture(hitView: title, windowPoint: CGPoint(x: 20, y: 60))
      #expect(ElementBuilder.element(from: shown.capture).nodes.first?.text == "Jane Doe")
    }

    @Test func plainViewsAreDeadTapsAttributedToTheHitView() {
      let label = fixture.add(UILabel())
      label.text = "Just text"

      let (element, isDead) = element(label)
      #expect(isDead)
      #expect(element.nodes[0].className == "UILabel" && element.nodes[0].text == "Just text")
    }

    @Test func disabledControlsPassTheTapToAnInteractiveAncestor() {
      let row = fixture.add(UIView())
      row.addGestureRecognizer(UITapGestureRecognizer())
      let button = UIButton(type: .system)
      button.isEnabled = false
      row.addSubview(button)

      let (element, isDead) = element(button)
      #expect(!isDead)
      #expect(element.nodes[0].className == "UIView")
    }

    @Test func cellsAndAccessibilityButtonsAreInteractiveAndCellLabelsAreNotRead() {
      let cell = fixture.add(UITableViewCell(style: .default, reuseIdentifier: nil))
      cell.textLabel?.text = "Row title"
      cell.layoutIfNeeded()
      let custom = fixture.add(UIView())
      custom.isAccessibilityElement = true
      custom.accessibilityTraits = .button
      custom.accessibilityLabel = "Close"

      let cellElement = element(cell.textLabel ?? cell).0
      #expect(cellElement.nodes[0].className == "UITableViewCell")
      #expect(cellElement.nodes[0].accessibilityLabel == nil)
      let customElement = element(custom).0
      #expect(customElement.nodes[0].accessibilityLabel == "Close")
      #expect(!ViewCapture.isInteractive(UIView()))
    }

    @Test func nodesStopAtThirtyAndTextAtFourButTheSelectorCoversTheWholeChain() {
      var parent: UIView = fixture.add(UIView())
      for _ in 0..<40 {
        let child = UILabel()
        child.text = "nested"
        parent.addSubview(child)
        parent = child
      }
      let button = UIButton(type: .system)
      button.setTitle("Deep", for: .normal)
      parent.addSubview(button)

      let element = element(button).0
      #expect(element.nodes.count == 30)
      #expect(element.nodes.prefix(4).compactMap(\.text) == ["Deep", "nested", "nested", "nested"])
      #expect(element.nodes.dropFirst(4).allSatisfy { $0.text == nil })
      #expect(element.selector.hasPrefix("…>") || element.selector.hasPrefix("[root]>"))
      #expect(element.selector.unicodeScalars.count <= 255)
    }

    @Test func genericClassNamesDropTheirArguments() {
      #expect(ClassInfo.displayName("Box<Int>") == "Box")
      #expect(ClassInfo.displayName("_UIHostingView<ModifiedContent<A, B>>") == "_UIHostingView")
    }
  }
#endif
