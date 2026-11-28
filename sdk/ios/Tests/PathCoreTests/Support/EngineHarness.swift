import Foundation

@testable import PathCore

/// A test clock that can be advanced without sleeping.
final class TestClock: @unchecked Sendable {
  private let lock = NSLock()
  private var current: Date

  init(_ start: Date = Date(timeIntervalSince1970: 1_800_000_000)) {
    current = start
  }

  var now: Date { lock.withLock { current } }

  func advance(by interval: TimeInterval) {
    lock.withLock { current += interval }
  }
}

/// An engine with a temporary store, stubbed network and a controllable clock.
final class EngineHarness: @unchecked Sendable {
  let host: String
  private var stubToken = UUID()
  let directory: URL
  /// Only a harness that created its directory deletes it.
  private let ownsDirectory: Bool
  let clock = TestClock()
  let engine: Engine
  private let lock = NSLock()
  private var replies: [StubURLProtocol.Reply] = []
  private var recorded: [StubURLProtocol.Request] = []
  private let availability: StorageAvailability
  /// Returned for `/v1/config` unless a test overrides it.
  var configReply = StubURLProtocol.Reply.json(404, "{}")

  /// Pass `directory` and `host` from another harness to simulate a relaunch of the same app.
  init(limits: QueueLimits = QueueLimits(), directory: URL? = nil, host: String? = nil) {
    self.host = host ?? "collector-\(UUID().uuidString.lowercased()).test"
    let resolved =
      directory
      ?? FileManager.default.temporaryDirectory.appendingPathComponent(
        "path-tests-\(UUID().uuidString)", isDirectory: true)
    self.directory = resolved
    ownsDirectory = directory == nil
    let clock = clock
    let availability = StorageAvailability()
    self.availability = availability
    engine = Engine(
      environment: EngineEnvironment(
        storageDirectory: {
          guard availability.isAvailable else { throw CocoaError(.fileReadNoPermission) }
          return resolved
        },
        makeURLSession: { StubURLProtocol.session() },
        now: { clock.now },
        // The longest delay in range: the first retry waits exactly one second, so tests can
        // inspect the backoff state before the retry fires.
        jitter: { $0.upperBound },
        limits: limits,
        observesLifecycle: false,
        monitorsNetwork: false,
        updatesProcessKillSwitch: false
      ))
    stubToken = StubURLProtocol.register(host: self.host) { [weak self] request in
      self?.reply(to: request) ?? .networkError
    }
  }

  deinit {
    StubURLProtocol.unregister(host: host, token: stubToken)
    if ownsDirectory { try? FileManager.default.removeItem(at: directory) }
  }

  /// While false, opening storage fails as it does on a device locked since boot.
  var isStorageAvailable: Bool {
    get { availability.isAvailable }
    set { availability.isAvailable = newValue }
  }

  var endpoint: URL { URL(string: "https://\(host)/ingest")! }

  func setUp(optIn: Bool = true, flushInterval: TimeInterval = 3600) {
    engine.submit(
      .setup(
        SetupRequest(
          writeKey: "test-write-key", endpoint: endpoint,
          options: PathOptions(flushInterval: flushInterval),
          screen: ScreenMetrics(width: 390, height: 844, density: 3))))
    if optIn { engine.submit(.optIn) }
  }

  /// Queues replies for `/v1/batch` in order; once exhausted, every batch gets a network error.
  func enqueue(_ newReplies: StubURLProtocol.Reply...) {
    lock.withLock { replies += newReplies }
  }

  var batchRequests: [StubURLProtocol.Request] {
    lock.withLock { recorded.filter { $0.url.path.hasSuffix("/v1/batch") } }
  }

  var configRequests: [StubURLProtocol.Request] {
    lock.withLock { recorded.filter { $0.url.path.hasSuffix("/v1/config") } }
  }

  /// Decoded batch envelopes, in request order.
  func batches() throws -> [[String: Any]] {
    try batchRequests.map { request in
      let json = try Gunzip.decompress(request.body)
      return try JSONSerialization.jsonObject(with: json) as? [String: Any] ?? [:]
    }
  }

  func pendingCount() -> Int {
    engine.inspect { $0.store?.count ?? -1 }
  }

  func pendingEvents() throws -> [[String: Any]] {
    try engine.inspect { engine in
      try (engine.store?.allPayloads() ?? []).map {
        try JSONSerialization.jsonObject(with: $0) as? [String: Any] ?? [:]
      }
    }
  }

  private func reply(to request: StubURLProtocol.Request) -> StubURLProtocol.Reply {
    lock.withLock {
      recorded.append(request)
      if request.url.path.hasSuffix("/v1/config") { return configReply }
      return replies.isEmpty ? .networkError : replies.removeFirst()
    }
  }
}

private final class StorageAvailability: @unchecked Sendable {
  private let lock = NSLock()
  private var value = true

  var isAvailable: Bool {
    get { lock.withLock { value } }
    set { lock.withLock { value = newValue } }
  }
}

extension StubURLProtocol.Reply {
  /// A 200 batch response with the given statuses by index.
  static func results(_ statuses: [String]) -> StubURLProtocol.Reply {
    let entries = statuses.enumerated().map { index, status in
      status == "drop"
        ? #"{"index":\#(index),"status":"drop","reason":"test"}"#
        : #"{"index":\#(index),"status":"\#(status)"}"#
    }
    return .json(200, #"{"results":[\#(entries.joined(separator: ","))]}"#)
  }

  static func accepted(_ count: Int) -> StubURLProtocol.Reply {
    results(Array(repeating: "accepted", count: count))
  }
}
