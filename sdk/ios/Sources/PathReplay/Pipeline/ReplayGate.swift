import CryptoKit
import Foundation
import PathCore

/// Sticky per-session sampling, the same rule on every SDK (`spec/replay/v1/replay.proto`): a
/// session is sampled when the first 8 bytes of SHA-256(lowercase session ID), read as a
/// big-endian unsigned integer divided by 2^64, are below the sample rate. A session is either
/// fully recorded or not at all, across launches and platforms.
enum ReplaySampling {
  static func unitValue(sessionID: String) -> Double {
    let digest = SHA256.hash(data: Data(sessionID.lowercased().utf8))
    let value = digest.prefix(8).reduce(UInt64(0)) { ($0 << 8) | UInt64($1) }
    // Exact for the comparison: Double(UInt64) rounds to 53 bits, as Android's conversion does.
    return Double(value) / 18_446_744_073_709_551_616.0
  }

  static func isSampled(sessionID: String, rate: Double) -> Bool {
    guard rate.isFinite, rate > 0 else { return false }
    if rate >= 1 { return true }
    return unitValue(sessionID: sessionID) < rate
  }
}

/// What the main thread needs to record a session.
struct RecordingSettings: Equatable, Sendable {
  var sessionID: String
  var maxFPS: Int
  var jpegQuality: Double
  var rules: MaskRuleSet
  /// The `drawHierarchy` cost measured on an earlier launch of this build, if any.
  var drawEstimateNanoseconds: UInt64?
}

enum ReplayOffReason: String, Equatable, Sendable {
  case notConfigured = "not_configured"
  case analyticsOptedOut = "analytics_opted_out"
  case replayNotOptedIn = "replay_not_opted_in"
  case killSwitch = "kill_switch"
  case remotelyDisabled = "remotely_disabled"
  case disabledByConfig = "replay_disabled_by_config"
  case noSession = "no_session"
  case notSampled = "not_sampled"
  case networkNotAllowed = "network_not_allowed"
  case disabledForSession = "disabled_for_session"
  case disabledForProcess = "disabled_for_process"
  case overBudget = "capture_over_budget"
}

enum ReplayDecision: Equatable, Sendable {
  case record(RecordingSettings)
  case off(ReplayOffReason)

  var settings: RecordingSettings? {
    if case .record(let settings) = self { return settings }
    return nil
  }
}

/// Whether to record and upload, from the engine state and replay's own switches.
enum ReplayGate {
  struct Switches: Equatable, Sendable {
    var isReplayOptedIn = false
    var isDisabledForProcess = false
    /// The session whose replay self-protection turned off.
    var disabledSessionID: String?
    /// Captures do not fit the main-thread budget on this device and build.
    var isOverBudget = false
  }

  static func decide(
    host: ReplayHostState?, switches: Switches, drawEstimateNanoseconds: UInt64? = nil
  ) -> ReplayDecision {
    if let reason = blockingReason(host: host, switches: switches) { return .off(reason) }
    guard let host else { return .off(.notConfigured) }
    let policy = host.config.replay
    guard let sessionID = host.sessionID, !sessionID.isEmpty else { return .off(.noSession) }
    guard ReplaySampling.isSampled(sessionID: sessionID, rate: policy.sampleRate) else {
      return .off(.notSampled)
    }
    guard switches.disabledSessionID != sessionID else { return .off(.disabledForSession) }
    guard !switches.isOverBudget else { return .off(.overBudget) }
    let isCellular = host.networkType == "cellular" || host.networkType == "other"
    let quality = isCellular ? policy.qualityCellular : policy.qualityWifi
    return .record(
      RecordingSettings(
        sessionID: sessionID, maxFPS: policy.maxFPS, jpegQuality: jpegQuality(quality),
        rules: MaskRuleSet(config: host.config), drawEstimateNanoseconds: drawEstimateNanoseconds))
  }

  /// Uploading needs everything recording does except sampling and an active session, so
  /// chunks of earlier sessions still leave the device.
  static func canUpload(host: ReplayHostState?, switches: Switches) -> Bool {
    guard blockingReason(host: host, switches: switches) == nil, let host else { return false }
    return !host.isUploadPaused && host.endpoint != nil && host.writeKey != nil
  }

  private static func blockingReason(host: ReplayHostState?, switches: Switches)
    -> ReplayOffReason?
  {
    if switches.isDisabledForProcess { return .disabledForProcess }
    guard let host, host.isConfigured else { return .notConfigured }
    if host.isTripped { return .killSwitch }
    guard host.isOptedIn else { return .analyticsOptedOut }
    guard switches.isReplayOptedIn else { return .replayNotOptedIn }
    if host.isRemotelyDisabled { return .remotelyDisabled }
    guard host.config.replay.isEnabled else { return .disabledByConfig }
    guard isNetworkAllowed(host.networkType, cellularAllowed: host.config.replay.isCellularAllowed)
    else { return .networkNotAllowed }
    return nil
  }

  /// Wi-Fi and Ethernet always; cellular (and `other`, which includes VPNs whose underlying
  /// link is unknown) only when the config allows it. Offline or unknown never.
  static func isNetworkAllowed(_ type: String, cellularAllowed: Bool) -> Bool {
    switch type {
    case "wifi", "ethernet": return true
    case "cellular", "other": return cellularAllowed
    default: return false
    }
  }

  static func jpegQuality(_ quality: ReplayQuality) -> Double {
    switch quality {
    case .low: return 0.4
    case .medium: return 0.5
    case .high: return 0.6
    }
  }
}
