import Testing

@testable import PathCore

struct TruncationTests {
  @Test func countsUnicodeCodePoints() {
    let emoji = String(repeating: "é", count: 300)
    let truncated = Truncation.string(emoji)
    #expect(truncated.unicodeScalars.count == 255)
    #expect(Truncation.string("short") == "short")
    #expect(Truncation.string(String(repeating: "a", count: 255)).count == 255)
  }

  @Test func neverSplitsAScalar() {
    let value = String(repeating: "😀", count: 300)
    let truncated = Truncation.string(value, maxLength: 3)
    #expect(truncated == "😀😀😀")
  }

  @Test func truncatesPropertyNamesAndValuesAndDropsEmptyNames() {
    let longName = String(repeating: "n", count: 400)
    let result = Truncation.properties([
      "": "dropped", longName: String(repeating: "v", count: 300), "ok": "value",
    ])
    #expect(result.count == 2)
    #expect(result["ok"] == "value")
    let kept = result[String(repeating: "n", count: 255)]
    #expect(kept?.count == 255)
  }

  @Test func keepsAtMost254PropertiesDeterministically() {
    let input = Dictionary(
      uniqueKeysWithValues: (0..<300).map { (String(format: "k%03d", $0), "v") })
    let result = Truncation.properties(input)
    #expect(result.count == 254)
    #expect(result["k000"] != nil)
    #expect(result["k253"] != nil)
    #expect(result["k254"] == nil)
  }

  @Test func firstNameInOrderWinsWhenTruncationCollides() {
    let base = String(repeating: "x", count: 255)
    let result = Truncation.properties([base + "b": "second", base + "a": "first"])
    #expect(result == [base: "first"])
  }

  @Test func eventPropertiesWinOverSuperPropertiesUnderTheCap() {
    let superProperties = Dictionary(
      uniqueKeysWithValues: (0..<254).map { (String(format: "a%03d", $0), "super") })
    let own = Dictionary(uniqueKeysWithValues: (0..<10).map { ("z\($0)", "event") })
      .merging(["a000": "event"]) { $1 }
    let result = Truncation.eventProperties(own, superProperties: superProperties)
    #expect(result.count == 254)
    #expect(own.allSatisfy { result[$0.key] == "event" })
    // The room left is filled with super properties in name order.
    #expect(result["a001"] == "super" && result["a243"] == "super")
    #expect(result["a244"] == nil)
  }
}
