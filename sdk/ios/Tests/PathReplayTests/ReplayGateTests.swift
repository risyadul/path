import Foundation
import PathCore
import Testing

@testable import PathReplay

@Suite("Replay gating and sampling")
struct ReplayGateTests {
  private static let host = FakeHost.recordingState(host: "gate.example")
  private static let optedIn = ReplayGate.Switches(isReplayOptedIn: true)

  @Test func samplingIsStickyPerSession() {
    for index in 0..<200 {
      let session = "0190a000-0000-7000-8000-\(String(format: "%012d", index))"
      let first = ReplaySampling.isSampled(sessionID: session, rate: 0.3)
      for _ in 0..<3 {
        #expect(ReplaySampling.isSampled(sessionID: session, rate: 0.3) == first)
      }
      // A higher rate never drops a session a lower rate kept.
      if first { #expect(ReplaySampling.isSampled(sessionID: session, rate: 0.6)) }
    }
  }

  @Test func samplingFollowsTheRate() {
    let sessions = (0..<20_000).map { _ in UUIDv7.string(at: Date()) }
    let sampled = sessions.filter { ReplaySampling.isSampled(sessionID: $0, rate: 0.25) }.count
    #expect((4_400...5_600).contains(sampled), "sampled \(sampled) of 20000")
    #expect(sessions.allSatisfy { ReplaySampling.isSampled(sessionID: $0, rate: 1) })
    #expect(!sessions.contains { ReplaySampling.isSampled(sessionID: $0, rate: 0) })
    #expect(!sessions.contains { ReplaySampling.isSampled(sessionID: $0, rate: .nan) })
  }

  @Test func unitValueFollowsTheSharedRule() {
    // Same vector as Android's SamplingTest: SHA-256("abc") starts with ba7816bf8f01cfea.
    #expect(
      ReplaySampling.unitValue(sessionID: "abc") == Double(0xba78_16bf_8f01_cfea as UInt64) / 0x1p64
    )
    let session = "0190a000-0000-7000-8000-000000000001"
    #expect(
      ReplaySampling.unitValue(sessionID: session) == Double(0x77b1_c43e_08bd_324e as UInt64)
        / 0x1p64)
    // The session ID is lowercased first, so iOS's uppercase UUID strings agree with Android.
    #expect(
      ReplaySampling.unitValue(sessionID: session.uppercased())
        == ReplaySampling.unitValue(sessionID: session))
    #expect(ReplaySampling.isSampled(sessionID: session, rate: 0.47))
    #expect(!ReplaySampling.isSampled(sessionID: session, rate: 0.46))
  }

  @Test func recordsWhenEverythingAllows() throws {
    let decision = ReplayGate.decide(host: Self.host, switches: Self.optedIn)
    let settings = try #require(decision.settings)
    #expect(settings.sessionID == Self.host.sessionID)
    #expect(settings.maxFPS == 1)
    #expect(settings.jpegQuality == 0.4)
  }

  @Test(arguments: [
    ("consent", ReplayOffReason.replayNotOptedIn),
    ("analytics", .analyticsOptedOut),
    ("config", .disabledByConfig),
    ("remote", .remotelyDisabled),
    ("tripped", .killSwitch),
    ("cellular", .networkNotAllowed),
    ("offline", .networkNotAllowed),
    ("sampled", .notSampled),
    ("session", .noSession),
    ("unconfigured", .notConfigured),
    ("jank", .disabledForSession),
    ("process", .disabledForProcess),
    ("budget", .overBudget),
  ])
  func blocksRecording(change: String, reason: ReplayOffReason) {
    var host = Self.host
    var switches = Self.optedIn
    switch change {
    case "consent": switches.isReplayOptedIn = false
    case "analytics": host.isOptedIn = false
    case "config": host.config.replay.isEnabled = false
    case "remote": host.isRemotelyDisabled = true
    case "tripped": host.isTripped = true
    case "cellular": host.networkType = "cellular"
    case "offline": host.networkType = "none"
    case "sampled": host.config.replay.sampleRate = 0
    case "session": host.sessionID = nil
    case "unconfigured": host.isConfigured = false
    case "jank": switches.disabledSessionID = host.sessionID
    case "budget": switches.isOverBudget = true
    default: switches.isDisabledForProcess = true
    }
    #expect(ReplayGate.decide(host: host, switches: switches) == .off(reason))
  }

  @Test func cellularWhenAllowedUsesCellularQuality() throws {
    var host = Self.host
    host.networkType = "cellular"
    host.config.replay.isCellularAllowed = true
    host.config.replay.qualityCellular = .medium
    host.config.replay.qualityWifi = .high
    #expect(
      try #require(ReplayGate.decide(host: host, switches: Self.optedIn).settings).jpegQuality
        == 0.5)
    host.networkType = "wifi"
    #expect(
      try #require(ReplayGate.decide(host: host, switches: Self.optedIn).settings).jpegQuality
        == 0.6)
  }

  @Test func overBudgetStopsRecordingButNotUploads() {
    var switches = Self.optedIn
    switches.isOverBudget = true
    #expect(ReplayGate.canUpload(host: Self.host, switches: switches))
  }

  @Test func settingsCarryTheDrawEstimate() throws {
    let decision = ReplayGate.decide(
      host: Self.host, switches: Self.optedIn, drawEstimateNanoseconds: 2_500_000)
    #expect(try #require(decision.settings).drawEstimateNanoseconds == 2_500_000)
  }

  @Test func uploadsDoNotNeedSamplingButNeedEverythingElse() {
    var host = Self.host
    host.config.replay.sampleRate = 0
    host.sessionID = nil
    #expect(ReplayGate.canUpload(host: host, switches: Self.optedIn))
    host.isUploadPaused = true
    #expect(!ReplayGate.canUpload(host: host, switches: Self.optedIn))
    host.isUploadPaused = false
    host.networkType = "cellular"
    #expect(!ReplayGate.canUpload(host: host, switches: Self.optedIn))
    #expect(!ReplayGate.canUpload(host: Self.host, switches: .init()))
  }
}
