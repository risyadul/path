import CoreGraphics
import Foundation
import PathCore
import Testing

@testable import PathReplay

@Suite("Replay pipeline", .serialized)
struct ReplayPipelineTests {
  /// Recent, so the queue's age cap keeps the chunks.
  private static let t0 = ReplayPipeline.milliseconds(Date()) - 60_000

  // MARK: Consent

  @Test func recordsNothingWithoutReplayConsent() throws {
    let harness = PipelineHarness(replayOptedIn: false)
    #expect(harness.decision == .off(.replayNotOptedIn))
    harness.submit(PipelineHarness.frame(seed: 1, at: Self.t0))
    harness.pipeline.append([
      ReplayRecord(
        timestampMs: Self.t0, kind: .touch(ReplayTouch(phase: .down, x: 1, y: 1, pointerID: 0)))
    ])
    harness.closeChunk()
    #expect(harness.chunks.isEmpty)
    #expect(harness.stats.framesReceived == 0)

    harness.pipeline.setReplayConsent(true)
    harness.drain()
    #expect(harness.decision.settings != nil)
  }

  @Test func optOutDeletesQueuedChunksAndPersists() throws {
    let harness = PipelineHarness()
    harness.submit(PipelineHarness.frame(seed: 1, at: Self.t0))
    harness.host.state.isUploadPaused = true  // keep it queued
    harness.refresh()
    harness.closeChunk()
    #expect(harness.chunks.count == 1)
    harness.pipeline.setReplayConsent(false)
    harness.drain()
    #expect(harness.chunks.isEmpty)
    #expect(harness.decision == .off(.replayNotOptedIn))
    let store = try ReplayStore(parent: harness.directory, limits: ReplayLimits())
    #expect(!store.isReplayOptedIn)
  }

  @Test func analyticsOptOutDeletesQueuedChunks() throws {
    let harness = PipelineHarness()
    harness.host.state.isUploadPaused = true
    harness.refresh()
    harness.submit(PipelineHarness.frame(seed: 1, at: Self.t0))
    harness.closeChunk()
    #expect(harness.chunks.count == 1)
    harness.host.state.isOptedIn = false
    harness.refresh()
    #expect(harness.chunks.isEmpty)
    #expect(harness.decision == .off(.analyticsOptedOut))
  }

  // MARK: Secure screens

  @Test func secureScreenIsAnEmptyUnspecifiedFrameRecordedOnce() throws {
    let harness = PipelineHarness()
    harness.host.state.isUploadPaused = true
    harness.refresh()
    let viewport = ReplayViewport(width: 393, height: 852)
    harness.pipeline.submitSecurePlaceholder(timestampMs: Self.t0, viewport: viewport)
    harness.pipeline.submitSecurePlaceholder(timestampMs: Self.t0 + 1000, viewport: viewport)
    harness.submit(PipelineHarness.frame(seed: 1, at: Self.t0 + 2000))
    harness.pipeline.submitSecurePlaceholder(timestampMs: Self.t0 + 3000, viewport: viewport)
    harness.closeChunk()

    let chunk = try #require(try harness.decodedChunks().first)
    let frames = chunk.records.filter { $0.kind == 2 }
    #expect(frames.map(\.timestampMs) == [Self.t0, Self.t0 + 2000, Self.t0 + 3000])
    for index in [0, 2] {
      // Every field is at its proto3 default: no image bytes, IMAGE_FORMAT_UNSPECIFIED, no size.
      #expect(frames[index].fields.isEmpty, "\(frames[index].fields)")
    }
    #expect(frames[1].fields[2] != nil)
    #expect(harness.stats.securePlaceholders == 2)
  }

  // MARK: Chunks

  @Test func writesChunksWithIdentityViewportAndSortedRecords() throws {
    let harness = PipelineHarness()
    harness.host.state.isUploadPaused = true
    harness.refresh()
    harness.host.state.userID = "user-7"
    harness.pipeline.append([
      ReplayRecord(
        timestampMs: Self.t0 + 500,
        kind: .touch(ReplayTouch(phase: .up, x: 10, y: 20, pointerID: 0)))
    ])
    harness.submit(PipelineHarness.frame(seed: 1, at: Self.t0 + 100))
    harness.closeChunk()

    let chunks = try harness.decodedChunks()
    #expect(chunks.count == 1)
    let chunk = try #require(chunks.first)
    let state = harness.host.state
    #expect(chunk.sessionID == state.sessionID)
    #expect(chunk.anonymousID == state.anonymousID)
    #expect(chunk.userID == "user-7")
    #expect(chunk.chunkIndex == 0)
    #expect(chunk.context[1] == "1.2.3")
    #expect(chunk.records.map(\.kind) == [6, 2, 3])  // viewport, frame, touch: by time
    #expect(chunk.records.map(\.timestampMs) == [Self.t0 + 100, Self.t0 + 100, Self.t0 + 500])
    #expect(chunk.startedAtMs == Self.t0 + 100)
    #expect(chunk.endedAtMs == Self.t0 + 500)
    let frame = try #require(chunk.records.first { $0.kind == 2 })
    guard case .bytes(let jpeg) = frame.fields[1] else { throw MissingValue() }
    #expect(Array(jpeg.prefix(2)) == [0xFF, 0xD8])
    #expect(frame.fields[3]?.uint == 120)
    // Touches count as session activity; the touch is at the chunk's end.
    #expect(
      harness.host.sessionTouches == [Date(timeIntervalSince1970: Double(Self.t0 + 500) / 1000)])
  }

  @Test func framesOnlyDoNotTouchTheSession() throws {
    let harness = PipelineHarness()
    harness.host.state.isUploadPaused = true
    harness.refresh()
    harness.submit(PipelineHarness.frame(seed: 1, at: Self.t0))
    harness.closeChunk()
    #expect(harness.chunks.count == 1)
    #expect(harness.host.sessionTouches.isEmpty)
  }

  @Test func cutsChunksAtTheTargetSizeAndNumbersThem() throws {
    var limits = ReplayLimits()
    limits.chunkTargetBytes = 16 * 1024
    let harness = PipelineHarness(limits: limits)
    harness.host.state.isUploadPaused = true
    harness.refresh()
    for index in 0..<4 {
      harness.submit(
        PipelineHarness.frame(
          seed: UInt64(index), at: Self.t0 + Int64(index) * 1000, width: 200, height: 400))
    }
    let chunks = try harness.decodedChunks()
    #expect(chunks.count == 4)
    #expect(chunks.map(\.chunkIndex) == [0, 1, 2, 3])
    // Every chunk starts with a viewport record.
    #expect(chunks.allSatisfy { $0.records.first?.kind == 6 })
    for name in harness.chunks.map(\.name) {
      #expect(name.hasSuffix(".pb.gz"))
    }
  }

  @Test func closesChunksAfterTheMaximumDuration() async throws {
    var limits = ReplayLimits()
    limits.maxChunkDuration = 0.2
    let harness = PipelineHarness(limits: limits)
    harness.host.state.isUploadPaused = true
    harness.refresh()
    harness.submit(PipelineHarness.frame(seed: 1, at: Self.t0))
    #expect(harness.chunks.isEmpty)
    try await Task.sleep(nanoseconds: 600_000_000)
    harness.drain()
    #expect(harness.chunks.count == 1)
  }

  @Test func deduplicatesIdenticalFrames() throws {
    let harness = PipelineHarness()
    harness.host.state.isUploadPaused = true
    harness.refresh()
    harness.submit(PipelineHarness.frame(seed: 9, at: Self.t0))
    harness.submit(PipelineHarness.frame(seed: 9, at: Self.t0 + 1000))
    harness.submit(PipelineHarness.frame(seed: 10, at: Self.t0 + 2000))
    #expect(harness.stats.framesDeduplicated == 1)
    #expect(harness.stats.framesEncoded == 2)
  }

  @Test func dropsTheOpenChunkWhenTheUserChanges() throws {
    let harness = PipelineHarness()
    harness.host.state.isUploadPaused = true
    harness.refresh()
    harness.submit(PipelineHarness.frame(seed: 1, at: Self.t0))
    harness.host.state.anonymousID = "0190a000-0000-7000-8000-0000000000bb"  // reset()
    harness.closeChunk()
    #expect(harness.chunks.isEmpty)
    #expect(harness.stats.chunksDiscarded == 1)
  }

  @Test func putsEventsAndScreensOnTheTimeline() throws {
    let harness = PipelineHarness()
    harness.host.state.isUploadPaused = true
    harness.refresh()
    let state = harness.host.state
    harness.host.emit(
      RecordedEvent(
        eventID: "e1", name: "Checkout", type: "screen", sessionID: state.sessionID!,
        anonymousID: state.anonymousID,
        date: Date(timeIntervalSince1970: Double(Self.t0 + 1000) / 1000),
        screenName: "Checkout", screenSeq: 4))
    harness.host.emit(
      RecordedEvent(
        eventID: "e2", name: "Other session", type: "track", sessionID: "another",
        anonymousID: state.anonymousID,
        date: Date(timeIntervalSince1970: Double(Self.t0 + 2000) / 1000),
        screenName: "Checkout", screenSeq: 4))
    harness.drain()
    harness.closeChunk()
    let chunk = try #require(try harness.decodedChunks().first)
    #expect(chunk.records.map(\.kind) == [5, 4])
    #expect(chunk.records[0].fields[1]?.string == "e1")
    #expect(chunk.records[0].fields[3]?.string == "screen")
    #expect(chunk.records[1].fields[1]?.string == "Checkout")
    #expect(chunk.records[1].fields[2]?.uint == 4)
  }

  @Test func countsMaskingFallbacksOncePerConfig() throws {
    let harness = PipelineHarness()
    var config = try #require(
      RemoteConfigParser.parse(
        Data(
          #"{"replay":{"enabled":true,"sample_rate":1},"masking_rules":[{"match":{"xpath":"//a"},"action":"mask"}]}"#
            .utf8)))
    #expect(config.maskingRuleFallbackCount == 1)
    config.replay = harness.host.state.config.replay
    harness.host.state.config = config
    harness.refresh()
    harness.refresh()
    #expect(harness.stats.maskingRuleFallbacks == 1)
    #expect(harness.decision.settings?.rules.masksEverything == true)
  }

  @Test func selfProtectionDisablesTheSessionOnly() throws {
    let harness = PipelineHarness()
    harness.pipeline.disableForSession(reason: "capture_over_budget")
    harness.drain()
    #expect(harness.decision == .off(.disabledForSession))
    #expect(harness.stats.disabledReason == "capture_over_budget")
    harness.host.state.sessionID = "0190a000-0000-7000-8000-000000000002"
    harness.refresh()
    #expect(harness.decision.settings?.sessionID == "0190a000-0000-7000-8000-000000000002")
  }

  // MARK: Storage errors

  /// Replay's disk is its own problem: the session stops recording, the next one tries again,
  /// and the process-wide kill switch is never tripped.
  @MainActor @Test func storageErrorsDisableTheSessionOnly() throws {
    let harness = PipelineHarness()
    harness.host.state.isUploadPaused = true
    harness.refresh()
    let queue = try unwrap(harness.pipeline.inspect { $0.storeDirectory })
    try FileManager.default.removeItem(at: queue)
    try Data().write(to: queue)  // a file where the folder was: every write fails
    defer { try? FileManager.default.removeItem(at: queue) }

    harness.submit(PipelineHarness.frame(seed: 1, at: Self.t0))
    harness.closeChunk()
    #expect(harness.stats.storageFailures == 1)
    #expect(harness.stats.disabledReason == "storage_failure")
    #expect(harness.decision == .off(.disabledForSession))
    #expect(!PathKillSwitch.isTripped)

    harness.host.state.sessionID = "0190a000-0000-7000-8000-000000000002"
    harness.refresh()
    #expect(harness.decision.settings?.sessionID == "0190a000-0000-7000-8000-000000000002")
  }

  // MARK: Capture budget

  @Test func overBudgetVerdictStopsRecordingForThisBuildForSevenDays() throws {
    let clock = TestClock()
    let harness = PipelineHarness(now: clock.now)
    harness.pipeline.reportDrawCost(nanoseconds: 2_000_000)
    harness.pipeline.markOverBudget(drawEstimateNanoseconds: 6_000_000)
    harness.drain()
    #expect(harness.decision == .off(.overBudget))
    #expect(harness.stats.disabledReason == "capture_over_budget")
    // A new session in this process does not reset it.
    harness.host.state.sessionID = "0190a000-0000-7000-8000-000000000002"
    harness.refresh()
    #expect(harness.decision == .off(.overBudget))

    // The verdict is on disk: the next launch of the same build skips recording…
    let relaunch = PipelineHarness(directory: harness.directory, now: clock.now)
    #expect(relaunch.decision == .off(.overBudget))
    // …a new build measures again…
    let update = PipelineHarness(directory: harness.directory, now: clock.now, appBuild: "46")
    #expect(update.decision.settings != nil)
    #expect(update.decision.settings?.drawEstimateNanoseconds == nil)
    // …and the same build tries again after seven days.
    clock.advance(by: 7 * 24 * 60 * 60 + 1)
    let later = PipelineHarness(directory: harness.directory, now: clock.now)
    #expect(later.decision.settings != nil)
    #expect(later.decision.settings?.drawEstimateNanoseconds == 6_000_000)
  }

  @Test func drawEstimateIsPersistedForTheNextLaunch() throws {
    let harness = PipelineHarness()
    harness.pipeline.reportDrawCost(nanoseconds: 1_800_000)
    harness.submit(PipelineHarness.frame(seed: 1, at: Self.t0))
    harness.closeChunk()
    let relaunch = PipelineHarness(directory: harness.directory)
    #expect(relaunch.decision.settings?.drawEstimateNanoseconds == 1_800_000)
  }

  @Test func optOutKeepsTheCaptureVerdict() throws {
    let harness = PipelineHarness()
    harness.pipeline.markOverBudget(drawEstimateNanoseconds: 6_000_000)
    harness.pipeline.setReplayConsent(false)
    harness.pipeline.setReplayConsent(true)
    harness.drain()
    let relaunch = PipelineHarness(directory: harness.directory)
    #expect(relaunch.decision == .off(.overBudget))
  }

  // MARK: Upload

  /// Queues `count` chunks, then allows uploads. `replies` are registered first, because the
  /// upload pass starts as soon as uploads are allowed.
  private func queuedHarness(
    chunks count: Int = 1, network: String = "wifi", replies: [StubURLProtocol.Reply] = []
  ) -> PipelineHarness {
    let harness = PipelineHarness()
    harness.reply(replies)
    harness.host.state.isUploadPaused = true
    harness.refresh()
    for index in 0..<count {
      harness.submit(PipelineHarness.frame(seed: UInt64(index), at: Self.t0 + Int64(index) * 1000))
      harness.closeChunk()
    }
    harness.host.state.networkType = network
    harness.host.state.isUploadPaused = false
    harness.refresh()
    return harness
  }

  /// The engine state can be up to a refresh old; consent is read again right before each
  /// chunk is sent, so a chunk is never sent after an opt-out.
  @Test func rereadsConsentBeforeSendingEachChunk() async throws {
    let harness = PipelineHarness()
    harness.host.state.isUploadPaused = true
    harness.refresh()
    for index in 0..<2 {
      harness.submit(PipelineHarness.frame(seed: UInt64(index), at: Self.t0 + Int64(index) * 1000))
      harness.closeChunk()
    }
    let host = harness.host
    harness.onRequest {
      // The user opts out of analytics while the first chunk is in flight.
      host.state.isOptedIn = false
    }
    harness.host.state.isUploadPaused = false
    harness.refresh()
    await harness.uploadAndWait()

    #expect(harness.requests.count == 1)
    #expect(harness.chunks.isEmpty)  // the opt-out deleted the unsent one
  }

  @Test func uploadsGzippedProtobufAndDeletesOnSuccess() async throws {
    let harness = queuedHarness(chunks: 2)
    await harness.uploadAndWait()
    let requests = harness.requests
    #expect(requests.count == 2)
    let request = try #require(requests.first)
    #expect(request.method == "POST")
    #expect(request.url.path == "/v1/replay")
    #expect(request.headers["Authorization"] == "Bearer wk_test")
    #expect(request.headers["Content-Type"] == "application/x-protobuf")
    #expect(request.headers["Content-Encoding"] == "gzip")
    let chunk = try DecodedChunk(Gunzip.decompress(request.body))
    #expect(chunk.chunkIndex == 0)
    #expect(harness.chunks.isEmpty)
    #expect(harness.stats.chunksUploaded == 2)
  }

  @Test func doesNotUploadOnCellularUnlessAllowed() async throws {
    let harness = queuedHarness(network: "cellular")
    await harness.uploadAndWait()
    #expect(harness.requests.isEmpty)
    harness.host.state.config.replay.isCellularAllowed = true
    harness.refresh()
    await harness.uploadAndWait()
    #expect(harness.requests.count == 1)
  }

  @Test(arguments: [400, 413, 422])
  func dropsChunksTheCollectorRejects(status: Int) async throws {
    let harness = queuedHarness(chunks: 2, replies: [.json(status, #"{"code":"bad"}"#)])
    await harness.uploadAndWait()
    #expect(harness.requests.count == 2)  // the next chunk still goes out
    #expect(harness.chunks.isEmpty)
    #expect(harness.stats.chunksRejected == 1)
  }

  @Test(arguments: [401, 403, 404, 407])
  func pausesUploadsOnConfigurationErrors(status: Int) async throws {
    let harness = queuedHarness(chunks: 2, replies: [.json(status, "")])
    await harness.uploadAndWait()
    await harness.uploadAndWait()
    #expect(harness.requests.count == 1)
    #expect(harness.chunks.count == 2)
  }

  @Test func retriesLaterOnServerErrorsAndKeepsTheChunk() async throws {
    let harness = queuedHarness(replies: [.json(503, "", headers: ["Retry-After": "120"])])
    await harness.uploadAndWait()
    #expect(harness.requests.count == 1)
    #expect(harness.chunks.count == 1)
    #expect(harness.pipeline.inspect { $0.isRetryScheduled })
    #expect(harness.pipeline.inspect { $0.lastBackoffAttempt } == 1)
    // While the retry waits, new requests do not bypass it.
    await harness.uploadAndWait()
    #expect(harness.requests.count == 1)
  }

  @Test func retriesAfterNetworkErrors() async throws {
    let harness = queuedHarness(replies: [.networkError])
    await harness.uploadAndWait()
    #expect(harness.chunks.count == 1)
    #expect(harness.pipeline.inspect { $0.isRetryScheduled })
  }

  @Test func backgroundClosesTheChunkAndUploads() async throws {
    let harness = PipelineHarness()
    harness.refresh()
    harness.submit(PipelineHarness.frame(seed: 3, at: Self.t0))
    await withCheckedContinuation { continuation in
      harness.pipeline.enterBackground { continuation.resume() }
    }
    harness.drain()
    #expect(harness.requests.count == 1)
    #expect(harness.chunks.isEmpty)
  }
}
