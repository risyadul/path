import Foundation
import PathTestSupport
import Testing

@testable import PathCore

struct RemoteConfigTests {
  private func parse(_ json: String) throws -> RemoteConfig {
    try #require(RemoteConfigParser.parse(Data(json.utf8)))
  }

  @Test func readsTheKillSwitchAndBlockedVersions() throws {
    let config = try parse(
      #"{"kill_switch":true,"blocked_app_versions":["1.0","",3],"replay":{},"masking_rules":[]}"#)
    #expect(config.killSwitch)
    #expect(config.blockedAppVersions == ["1.0"])
    #expect(config.disablesSDK(appVersion: "2.0"))

    let blocked = try parse(#"{"kill_switch":false,"blocked_app_versions":["1.0"]}"#)
    #expect(blocked.disablesSDK(appVersion: "1.0"))
    #expect(!blocked.disablesSDK(appVersion: "1.0.1"))
  }

  @Test func toleratesMissingWrongTypedAndUnknownFields() throws {
    let config = try parse(#"{"kill_switch":"yes","blocked_app_versions":{},"future":1}"#)
    #expect(config == RemoteConfig())
    #expect(RemoteConfigParser.parse(Data("[]".utf8)) == nil)
    #expect(RemoteConfigParser.parse(Data("oops".utf8)) == nil)
  }

  @Test func clampsReplayValuesAndFallsBackToLowQuality() throws {
    let config = try parse(
      """
      {"replay":{"enabled":true,"sample_rate":4,"max_fps":9,"quality_wifi":"ultra",
      "quality_cellular":"medium","cellular_allowed":true,"new":1}}
      """)
    #expect(config.replay.isEnabled)
    #expect(config.replay.sampleRate == 1)
    #expect(config.replay.maxFPS == 5)
    #expect(config.replay.qualityWifi == .low)
    #expect(config.replay.qualityCellular == .medium)
    #expect(config.replay.isCellularAllowed)
  }

  @Test func appliesTheMaskingRuleFallbacks() throws {
    let config = try parse(
      """
      {"masking_rules":[
        {"match":{"class":"UITextField"},"action":"mask"},
        {"match":{"path_id":"home.card"},"action":"unmask"},
        {"match":{"path_id":"a","color":"red"},"action":"unmask"},
        {"match":{"path_id":"b"},"action":"unmask","note":"x"},
        {"match":{"selector":"s","shape":"round"},"action":"blur"},
        {"match":{"shape":"round"},"action":"mask"},
        {"action":"mask"},
        "junk"
      ]}
      """)
    #expect(
      config.maskingRules == [
        MaskingRule(action: .mask, className: "UITextField"),
        MaskingRule(action: .unmask, pathID: "home.card"),
        MaskingRule(action: .mask, selector: "s"),
        MaskingRule(action: .mask, matchesAll: true),
        MaskingRule(action: .mask, matchesAll: true),
      ])
    #expect(config.maskingRuleFallbackCount == 2)
  }

  @Test func readsTheSpecConfigFixtures() throws {
    let valid = try SpecFiles.fixtures("valid").filter { $0.name.hasPrefix("config-response--") }
    #expect(!valid.isEmpty)
    for (name, data) in valid {
      #expect(RemoteConfigParser.parse(data) != nil, "\(name)")
    }
    let extra = try #require(valid.first { $0.name == "config-response--extra-fields" })
    let config = try #require(RemoteConfigParser.parse(extra.data))
    #expect(config.blockedAppVersions == ["0.9.0"])
    #expect(config.replay.sampleRate == 0.125)
    // The unmask rule carries an unknown "note" field, so it is discarded.
    #expect(config.maskingRules == [MaskingRule(action: .mask, className: "EditText")])
    for (_, data) in try SpecFiles.fixtures("invalid") {
      _ = RemoteConfigParser.parse(data)
    }
  }

  @Test func buildsTheConfigRequestAndScopesTheCacheKey() throws {
    let endpoint = try #require(URL(string: "https://collector.example/base"))
    let request = ConfigRequest(
      endpoint: endpoint, writeKey: "secret-key", appVersion: "1.2 beta", sdkName: "path-ios",
      sdkVersion: "0.1.0")
    let urlRequest = try #require(request.make(etag: "\"v1\""))
    #expect(
      urlRequest.url?.absoluteString
        == "https://collector.example/base/v1/config?app_version=1.2%20beta&sdk_name=path-ios&sdk_version=0.1.0"
    )
    #expect(urlRequest.value(forHTTPHeaderField: "Authorization") == "Bearer secret-key")
    #expect(urlRequest.value(forHTTPHeaderField: "If-None-Match") == "\"v1\"")
    #expect(!request.cacheKey.contains("secret-key"))

    let otherVersion = ConfigRequest(
      endpoint: endpoint, writeKey: "secret-key", appVersion: "1.3", sdkName: "path-ios",
      sdkVersion: "0.1.0")
    let otherKey = ConfigRequest(
      endpoint: endpoint, writeKey: "other", appVersion: "1.2 beta", sdkName: "path-ios",
      sdkVersion: "0.1.0")
    #expect(Set([request.cacheKey, otherVersion.cacheKey, otherKey.cacheKey]).count == 3)
    #expect(
      ConfigRequest(
        endpoint: endpoint, writeKey: "k", appVersion: "", sdkName: "n", sdkVersion: "v"
      ).appVersion == "unknown")
  }
}
