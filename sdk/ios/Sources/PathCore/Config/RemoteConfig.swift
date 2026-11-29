import Foundation

package enum ReplayQuality: String, Equatable, Sendable {
  case low, medium, high
}

package struct ReplayPolicy: Equatable, Sendable {
  package var isEnabled = false
  package var sampleRate = 0.0
  package var maxFPS = 5
  package var qualityWifi = ReplayQuality.low
  package var qualityCellular = ReplayQuality.low
  package var isCellularAllowed = false

  package init() {}
}

package struct MaskingRule: Equatable, Sendable {
  package enum Action: Equatable, Sendable {
    case mask, unmask
  }

  package var action: Action
  package var className: String?
  package var pathID: String?
  package var selector: String?
  /// Set when a mask rule had no criteria this SDK understands: it masks every element.
  package var matchesAll = false
}

/// `GET /v1/config` as this SDK understands it. Replay settings are parsed here so every module
/// shares one reader; only the kill switch and blocked versions are enforced by PathCore.
package struct RemoteConfig: Equatable, Sendable {
  package var killSwitch = false
  package var blockedAppVersions: Set<String> = []
  package var replay = ReplayPolicy()
  package var maskingRules: [MaskingRule] = []
  /// Value for the `path.config.masking_rule_fallback` counter.
  package var maskingRuleFallbackCount = 0

  package init() {}

  package func disablesSDK(appVersion: String) -> Bool {
    killSwitch || blockedAppVersions.contains(appVersion)
  }
}

/// Tolerant reader for `config-response.json`, following spec/README.md: unknown fields are
/// ignored, unknown replay qualities become `low`, unmask rules with anything unknown are
/// discarded, and other unfamiliar rules fail closed to `mask`.
package enum RemoteConfigParser {
  private static let ruleFields: Set<String> = ["match", "action"]
  private static let matchKeys: Set<String> = ["class", "path_id", "selector"]

  /// Returns nil when the body is not a JSON object, so the caller keeps its current config.
  package static func parse(_ data: Data) -> RemoteConfig? {
    guard let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
      return nil
    }
    var config = RemoteConfig()
    config.killSwitch = boolean(object["kill_switch"]) ?? false
    let versions = object["blocked_app_versions"] as? [Any] ?? []
    config.blockedAppVersions = Set(versions.compactMap { $0 as? String }.filter { !$0.isEmpty })
    if let replay = object["replay"] as? [String: Any] {
      config.replay = parseReplay(replay)
    }
    for case let rule as [String: Any] in object["masking_rules"] as? [Any] ?? [] {
      guard let parsed = parseRule(rule) else { continue }
      if parsed.matchesAll { config.maskingRuleFallbackCount += 1 }
      config.maskingRules.append(parsed)
    }
    return config
  }

  private static func parseReplay(_ object: [String: Any]) -> ReplayPolicy {
    var policy = ReplayPolicy()
    policy.isEnabled = boolean(object["enabled"]) ?? false
    if let rate = number(object["sample_rate"]) {
      policy.sampleRate = min(max(rate, 0), 1)
    }
    if let fps = number(object["max_fps"]) {
      policy.maxFPS = Int(min(max(fps.rounded(.down), 1), 5))
    }
    policy.qualityWifi = quality(object["quality_wifi"])
    policy.qualityCellular = quality(object["quality_cellular"])
    policy.isCellularAllowed = boolean(object["cellular_allowed"]) ?? false
    return policy
  }

  private static func parseRule(_ rule: [String: Any]) -> MaskingRule? {
    let match = rule["match"] as? [String: Any] ?? [:]
    let criteria = match.filter { matchKeys.contains($0.key) }.compactMapValues { value in
      (value as? String).flatMap { $0.isEmpty ? nil : $0 }
    }
    if rule["action"] as? String == "unmask" {
      let hasUnknown =
        rule.keys.contains { !ruleFields.contains($0) }
        || match.keys.contains { !matchKeys.contains($0) }
      // An unmask rule must be fully understood, otherwise it could expose sensitive content.
      guard !hasUnknown, !criteria.isEmpty, criteria.count == match.count else { return nil }
      return MaskingRule(
        action: .unmask, className: criteria["class"], pathID: criteria["path_id"],
        selector: criteria["selector"])
    }
    return MaskingRule(
      action: .mask, className: criteria["class"], pathID: criteria["path_id"],
      selector: criteria["selector"], matchesAll: criteria.isEmpty)
  }

  private static func quality(_ value: Any?) -> ReplayQuality {
    (value as? String).flatMap(ReplayQuality.init(rawValue:)) ?? .low
  }

  private static func boolean(_ value: Any?) -> Bool? {
    guard let number = value as? NSNumber, CFGetTypeID(number) == CFBooleanGetTypeID() else {
      return nil
    }
    return number.boolValue
  }

  private static func number(_ value: Any?) -> Double? {
    guard let number = value as? NSNumber, CFGetTypeID(number) != CFBooleanGetTypeID() else {
      return nil
    }
    let double = number.doubleValue
    return double.isFinite ? double : nil
  }
}
