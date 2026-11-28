import Foundation
import Testing

struct PrivacyManifestTests {
  private static let manifest = URL(fileURLWithPath: #filePath)
    .deletingLastPathComponent()  // PathCoreTests
    .deletingLastPathComponent()  // Tests
    .deletingLastPathComponent()  // sdk/ios
    .appendingPathComponent("Sources/PathCore/PrivacyInfo.xcprivacy")

  private func load() throws -> [String: Any] {
    let data = try Data(contentsOf: Self.manifest)
    let plist = try PropertyListSerialization.propertyList(from: data, format: nil)
    return try #require(plist as? [String: Any])
  }

  @Test func declaresTheCollectedDataTypesAsLinkedAnalyticsWithoutTracking() throws {
    let manifest = try load()
    #expect(manifest["NSPrivacyTracking"] as? Bool == false)
    let entries = try #require(manifest["NSPrivacyCollectedDataTypes"] as? [[String: Any]])
    let types = entries.compactMap { $0["NSPrivacyCollectedDataType"] as? String }
    #expect(
      Set(types) == [
        "NSPrivacyCollectedDataTypeDeviceID", "NSPrivacyCollectedDataTypeUserID",
        "NSPrivacyCollectedDataTypeProductInteraction",
        // The collector derives a coarse location from the request IP address.
        "NSPrivacyCollectedDataTypeCoarseLocation",
      ])
    #expect(types.count == entries.count)
    for entry in entries {
      #expect(entry["NSPrivacyCollectedDataTypeLinked"] as? Bool == true)
      #expect(entry["NSPrivacyCollectedDataTypeTracking"] as? Bool == false)
      #expect(
        entry["NSPrivacyCollectedDataTypePurposes"] as? [String] == [
          "NSPrivacyCollectedDataTypePurposeAnalytics"
        ])
    }
  }

  @Test func keepsTheBootTimeReason() throws {
    let apis = try #require(try load()["NSPrivacyAccessedAPITypes"] as? [[String: Any]])
    #expect(apis.count == 1)
    #expect(
      apis.first?["NSPrivacyAccessedAPIType"] as? String
        == "NSPrivacyAccessedAPICategorySystemBootTime")
    #expect(apis.first?["NSPrivacyAccessedAPITypeReasons"] as? [String] == ["35F9.1"])
  }
}
