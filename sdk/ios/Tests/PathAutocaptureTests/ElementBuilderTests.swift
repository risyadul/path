import PathCore
import Testing

@testable import PathAutocapture

struct ElementBuilderTests {
  private func view(
    _ name: String, id: String? = nil, label: String? = nil, text: String? = nil, index: Int = 0
  ) -> CapturedView {
    CapturedView(
      className: name, identifier: id, accessibilityLabel: label, text: text, index: index)
  }

  private func capture(_ ancestry: [CapturedView], reachesRoot: Bool = true) -> TapCapture {
    TapCapture(
      ancestry: ancestry, reachesRoot: reachesRoot, pathID: nil, x: 4, y: 5,
      frame: CapturedRect(x: 0, y: 0, width: 10, height: 10))
  }

  @Test func selectorRunsFromTheRootToTheTargetWithIndexesAndIdentifiers() {
    let element = ElementBuilder.element(
      from: capture([
        view("UIButton", id: "pay", index: 2),
        view("UIStackView", index: 0),
        view("UIView", index: 1),
        view("UIWindow"),
      ]))

    #expect(element.selector == "[root]>UIView:eq(1)>UIStackView:eq(0)>UIButton:eq(2)#pay")
    #expect(element.nodes.map(\.className) == ["UIButton", "UIStackView", "UIView", "UIWindow"])
    #expect(element.nodes.first?.resID == "pay")
    #expect(element.interaction == .tap)
  }

  @Test func selectorKeepsTheTargetEndWhenTooLong() {
    let ancestry = (0..<40).map { view("VeryLongContainerClassName\($0)", index: $0) }
    let selector = ElementBuilder.selector(for: capture(ancestry + [view("UIWindow")]))

    #expect(selector.unicodeScalars.count <= 255)
    #expect(selector.hasPrefix("…>"))
    #expect(selector.hasSuffix(">VeryLongContainerClassName0:eq(0)"))
  }

  @Test func selectorMarksAChainThatDoesNotReachTheRoot() {
    let selector = ElementBuilder.selector(
      for: capture([view("UIButton"), view("UIView")], reachesRoot: false))
    #expect(selector == "…>UIView:eq(0)>UIButton:eq(0)")
  }

  @Test func selectorEscapesSeparatorsInIdentifiers() {
    let selector = ElementBuilder.selector(
      for: capture([view("UIButton", id: "a>b#c"), view("UIWindow")]))
    #expect(selector == "[root]>UIButton:eq(0)#a_b_c")
  }

  @Test func nodesAreCappedAtThirtyAndOnlyTheFirstFourCarryText() {
    let ancestry = (0..<40).map { view("V\($0)", label: "label \($0)", text: "text \($0)") }
    let nodes = ElementBuilder.nodes(for: capture(ancestry))

    #expect(nodes.count == 30)
    #expect(nodes.prefix(4).allSatisfy { $0.text != nil })
    #expect(nodes.dropFirst(4).allSatisfy { $0.text == nil })
    #expect(nodes.allSatisfy { $0.accessibilityLabel != nil })
  }

  @Test func labelsAndTextAreTrimmedAndCappedAt64() {
    let long = String(repeating: "é", count: 100)
    let nodes = ElementBuilder.nodes(
      for: capture([view("UILabel", label: "  \n  ", text: "  \(long)  ")]))

    #expect(nodes[0].accessibilityLabel == nil)
    #expect(nodes[0].text?.unicodeScalars.count == 64)
  }

  @Test func coordinatesAreFiniteRoundedAndClamped() {
    #expect(ElementBuilder.coordinate(.nan) == 0)
    #expect(ElementBuilder.coordinate(.infinity) == 0)
    #expect(ElementBuilder.coordinate(1e9) == 100_000)
    #expect(ElementBuilder.coordinate(44.333333) == 44.33)
  }

  @Test func maskMarkerIsSplitFromTheIdentifier() {
    #expect(PathMasking.parse("path-mask") == (nil, true))
    #expect(PathMasking.parse("card.path-mask") == ("card", true))
    #expect(PathMasking.parse("card") == ("card", false))
    #expect(PathMasking.parse("") == (nil, false))
  }
}
