import Foundation
import PathCore
import Testing

@testable import PathReplay

@Suite("Replay masking rules")
struct MaskRuleTests {
  private static func config(_ json: String) throws -> RemoteConfig {
    try #require(RemoteConfigParser.parse(Data(json.utf8)))
  }

  private static func rules(_ masking: String) throws -> MaskRuleSet {
    let json = """
      {"kill_switch":false,"blocked_app_versions":[],"replay":{"enabled":true},
       "masking_rules":\(masking)}
      """
    return MaskRuleSet(config: try config(json))
  }

  private static func path(_ selector: String) -> ArraySlice<SelectorSegment> {
    MaskRuleSet.parse(selector: selector)!.segments[...]
  }

  // MARK: Precedence

  @Test func secureInputIsAlwaysMasked() {
    let unmaskEverything = MaskPolicy.Inputs(
      isSecure: true, isTextInput: true, isSensitiveByDefault: true, local: .unmask,
      remote: .unmask, inheritsUnmask: true)
    #expect(MaskPolicy.resolve(unmaskEverything) == .mask)
  }

  @Test func maskOnTheViewBeatsUnmaskOnTheView() {
    #expect(MaskPolicy.resolve(.init(local: .mask, remote: .unmask)) == .mask)
    #expect(MaskPolicy.resolve(.init(local: .unmask, remote: .mask)) == .mask)
  }

  @Test func viewRuleBeatsParentRule() {
    // A parent unmask does not override a mask on the child…
    #expect(MaskPolicy.resolve(.init(remote: .mask, inheritsUnmask: true)) == .mask)
    // …and an unmask on the child shows it even though it is sensitive.
    #expect(MaskPolicy.resolve(.init(isSensitiveByDefault: true, local: .unmask)) == .unmaskSubtree)
  }

  @Test func unmaskedParentShowsTextButNotInputs() {
    #expect(
      MaskPolicy.resolve(.init(isSensitiveByDefault: true, inheritsUnmask: true)) == .unmaskSubtree)
    #expect(
      MaskPolicy.resolve(.init(isTextInput: true, isSensitiveByDefault: true, inheritsUnmask: true))
        == .mask)
    #expect(
      MaskPolicy.resolve(.init(isTextInput: true, isSensitiveByDefault: true, local: .unmask))
        == .unmaskSubtree)
  }

  /// Web content, SwiftUI roots and video draw what no view property describes, so only an
  /// unmask on that view itself reveals them.
  @Test func inheritedUnmaskNeverRevealsOpaqueContent() {
    let opaque = MaskPolicy.Inputs(isOpaque: true, isSensitiveByDefault: true)
    var inherited = opaque
    inherited.inheritsUnmask = true
    #expect(MaskPolicy.resolve(opaque) == .mask)
    #expect(MaskPolicy.resolve(inherited) == .mask)
    var direct = opaque
    direct.local = .unmask
    #expect(MaskPolicy.resolve(direct) == .unmaskSubtree)
    direct.local = .none
    direct.remote = .unmask
    #expect(MaskPolicy.resolve(direct) == .unmaskSubtree)
  }

  @Test func defaultsMaskOnlySensitiveViews() {
    #expect(MaskPolicy.resolve(.init(isSensitiveByDefault: true)) == .mask)
    #expect(MaskPolicy.resolve(.init()) == .show)
  }

  // MARK: Remote rules

  @Test func matchesClassAgainstAnyName() throws {
    let set = try Self.rules(#"[{"match":{"class":"PriceLabel"},"action":"mask"}]"#)
    #expect(set.candidates(forClassNames: ["Shop.PriceLabel", "PriceLabel", "UILabel"]) == [0])
    #expect(set.candidates(forClassNames: ["UILabel"]).isEmpty)
  }

  @Test func requiresEveryCriterion() throws {
    let set = try Self.rules(
      #"[{"match":{"class":"UILabel","path_id":"total"},"action":"unmask"}]"#)
    let candidates = set.candidates(forClassNames: ["UILabel"])
    #expect(set.decision(candidates: candidates, pathID: "total", path: []) == .unmask)
    #expect(set.decision(candidates: candidates, pathID: "other", path: []) == .none)
    #expect(set.decision(candidates: [], pathID: "total", path: []) == .none)
  }

  @Test func maskRuleWinsOverUnmaskRuleOnTheSameView() throws {
    let set = try Self.rules(
      #"""
      [{"match":{"path_id":"total"},"action":"unmask"},
       {"match":{"class":"UILabel"},"action":"mask"}]
      """#)
    let candidates = set.candidates(forClassNames: ["UILabel"])
    #expect(set.decision(candidates: candidates, pathID: "total", path: []) == .mask)
  }

  @Test func matchesSelectorSuffixesAndAnchoredPaths() throws {
    let set = try Self.rules(
      #"""
      [{"match":{"selector":"UITableViewCell>UILabel:eq(1)"},"action":"unmask"},
       {"match":{"selector":"[root]>UIView:eq(0)>CardView#card"},"action":"mask"}]
      """#)
    let all = set.candidates(forClassNames: [])
    #expect(set.usesSelectors)
    let label = Self.path(
      "[root]>UIView:eq(0)>UITableView:eq(2)>UITableViewCell:eq(5)>UILabel:eq(1)")
    #expect(set.decision(candidates: all, pathID: nil, path: label) == .unmask)
    let otherLabel = Self.path("[root]>UIView:eq(0)>UITableViewCell:eq(5)>UILabel:eq(0)")
    #expect(set.decision(candidates: all, pathID: nil, path: otherLabel) == .none)
    let card = Self.path("[root]>UIView:eq(0)>CardView:eq(3)#card")
    #expect(set.decision(candidates: all, pathID: nil, path: card) == .mask)
    let nestedCard = Self.path("[root]>UIView:eq(0)>UIView:eq(0)>CardView:eq(3)#card")
    #expect(set.decision(candidates: all, pathID: nil, path: nestedCard) == .none)
  }

  @Test func malformedSelectorDropsUnmaskAndFailsClosedForMask() throws {
    let unmask = try Self.rules(#"[{"match":{"selector":"UILabel:eq(x)"},"action":"unmask"}]"#)
    #expect(unmask.rules.isEmpty)
    #expect(!unmask.masksEverything)

    let mask = try Self.rules(#"[{"match":{"selector":">>"},"action":"mask"}]"#)
    #expect(mask.masksEverything)
    #expect(mask.fallbackCount == 1)

    let withClass = try Self.rules(
      #"[{"match":{"selector":">>","class":"UILabel"},"action":"mask"}]"#)
    #expect(!withClass.masksEverything)
    #expect(withClass.rules.first?.className == "UILabel")
  }

  @Test func countsMaskAllFallbacks() throws {
    let set = try Self.rules(
      #"""
      [{"match":{"xpath":"//label"},"action":"mask"},
       {"match":{"xpath":"//img"},"action":"blur"},
       {"match":{"class":"UILabel","xpath":"//x"},"action":"unmask"}]
      """#)
    #expect(set.masksEverything)
    #expect(set.fallbackCount == 2)
    #expect(set.rules.isEmpty)  // the unmask rule with an unknown key is discarded
  }

  @Test func unknownMaskKeysKeepTheKnownCriteria() throws {
    let set = try Self.rules(#"[{"match":{"class":"UILabel","xpath":"//x"},"action":"mask"}]"#)
    #expect(!set.masksEverything)
    #expect(set.fallbackCount == 0)
    #expect(set.rules == [MaskRuleSet.Rule(action: .mask, className: "UILabel")])
  }

  @Test(
    arguments: [
      ("UILabel", "UILabel", nil, nil),
      ("UILabel:eq(2)", "UILabel", 2, nil),
      ("UILabel#price", "UILabel", nil, "price"),
      ("UILabel:eq(0)#price", "UILabel", 0, "price"),
    ] as [(String, String, Int?, String?)])
  func parsesSelectorSegments(text: String, className: String, index: Int?, identifier: String?) {
    let segment = SelectorSegment(parsing: Substring(text))
    #expect(segment == SelectorSegment(className: className, index: index, identifier: identifier))
  }

  @Test(arguments: ["", ":eq(1)", "UILabel:eq(-1)", "UILabel:eq(1", "UILabel#"])
  func rejectsMalformedSegments(text: String) {
    #expect(SelectorSegment(parsing: Substring(text)) == nil)
  }
}
