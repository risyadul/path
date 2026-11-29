import CoreGraphics
import Foundation
import PathCore

@testable import PathReplay

/// A pipeline over a temporary directory, a fake engine and a stubbed collector host.
final class PipelineHarness: @unchecked Sendable {
  let host: FakeHost
  let pipeline: ReplayPipeline
  let directory: URL
  let hostName: String
  private let lock = NSLock()
  private var requestsStorage: [StubURLProtocol.Request] = []
  private var replies: [StubURLProtocol.Reply] = []
  private var requestHook: (@Sendable () -> Void)?
  private var token: UUID?

  var requests: [StubURLProtocol.Request] { lock.withLock { requestsStorage } }

  private let ownsDirectory: Bool

  /// Pass the `directory` of another harness to reopen its queue, as a relaunch would; the
  /// first harness keeps ownership and deletes it.
  init(
    limits: ReplayLimits = ReplayLimits(), replayOptedIn: Bool = true, directory: URL? = nil,
    now: @escaping @Sendable () -> Date = { Date() }, appBuild: String? = nil
  ) {
    hostName = "replay-\(UUID().uuidString.prefix(8).lowercased()).test"
    ownsDirectory = directory == nil
    self.directory =
      directory
      ?? FileManager.default.temporaryDirectory
      .appendingPathComponent("path-replay-\(UUID().uuidString)", isDirectory: true)
    var state = FakeHost.recordingState(host: hostName)
    if let appBuild { state.context.appBuild = appBuild }
    host = FakeHost(state)
    let directory = self.directory
    pipeline = ReplayPipeline(
      environment: ReplayEnvironment(
        host: host, storageDirectory: { directory },
        makeURLSession: { StubURLProtocol.session() }, now: now, jitter: { $0.upperBound },
        limits: limits, refreshInterval: nil))
    token = StubURLProtocol.register(host: hostName) { [weak self] request in
      guard let self else { return .json(500, "") }
      let (reply, hook) = self.lock.withLock {
        self.requestsStorage.append(request)
        let reply =
          self.replies.isEmpty ? StubURLProtocol.Reply.json(200, "") : self.replies.removeFirst()
        return (reply, self.requestHook)
      }
      hook?()
      return reply
    }
    if replayOptedIn { pipeline.setReplayConsent(true) }
    pipeline.start()
    drain()
  }

  deinit {
    if let token { StubURLProtocol.unregister(host: hostName, token: token) }
    if ownsDirectory { try? FileManager.default.removeItem(at: directory) }
  }

  /// Runs on the URL loading thread for each request, before its reply.
  func onRequest(_ hook: @escaping @Sendable () -> Void) {
    lock.withLock { requestHook = hook }
  }

  func reply(_ replies: StubURLProtocol.Reply...) {
    reply(replies)
  }

  func reply(_ replies: [StubURLProtocol.Reply]) {
    lock.withLock { self.replies.append(contentsOf: replies) }
  }

  /// Waits for queued work, including work the fake host's callbacks queued in turn.
  func drain() {
    for _ in 0..<4 { pipeline.inspect { _ in } }
  }

  func uploadAndWait() async {
    await withCheckedContinuation { continuation in
      pipeline.uploadNow { continuation.resume() }
    }
    drain()
  }

  func refresh() {
    pipeline.refresh()
    drain()
  }

  var decision: ReplayDecision { pipeline.inspect { $0.currentDecision } }
  var stats: ReplayStats { pipeline.inspect { $0.stats } }
  var chunks: [QueuedChunk] { pipeline.inspect { $0.queuedChunks } }

  func closeChunk() {
    pipeline.inspect { $0.closeChunkForTesting() }
    drain()
  }

  /// Decoded chunks in queue order.
  func decodedChunks() throws -> [DecodedChunk] {
    let directory = try unwrap(pipeline.inspect { $0.storeDirectory })
    return try chunks.map {
      try DecodedChunk(
        Gunzip.decompress(Data(contentsOf: directory.appendingPathComponent($0.name))))
    }
  }

  func submit(_ frame: CapturedFrame) {
    pipeline.submit(frame) {}
    drain()
  }

  static func frame(
    seed: UInt64, at timestampMs: Int64, width: Int = 120, height: Int = 240,
    masks: [CGRect] = [], viewport: ReplayViewport = ReplayViewport(width: 393, height: 786)
  ) -> CapturedFrame {
    let bitmap = CapturedBitmap(widthPx: width, heightPx: height)!
    var state = seed &+ 0x9E37_79B9_7F4A_7C15
    let context = bitmap.context
    let words = context.bytesPerRow * context.height / 8
    let data = context.data!.bindMemory(to: UInt64.self, capacity: words)
    for index in 0..<words {
      state = state &* 6_364_136_223_846_793_005 &+ 1_442_695_040_888_963_407
      data[index] = state
    }
    return CapturedFrame(
      bitmap: bitmap, masks: masks, timestampMs: timestampMs, viewport: viewport,
      pxPerPoint: Float(width) / viewport.width)
  }
}

/// A settable wall clock for the pipeline.
final class TestClock: @unchecked Sendable {
  private let lock = NSLock()
  private var date = Date(timeIntervalSince1970: 1_780_000_000)

  var now: @Sendable () -> Date { { [self] in lock.withLock { date } } }

  func advance(by interval: TimeInterval) {
    lock.withLock { date += interval }
  }
}

struct MissingValue: Error {}

func unwrap<T>(_ value: T?) throws -> T {
  guard let value else { throw MissingValue() }
  return value
}
