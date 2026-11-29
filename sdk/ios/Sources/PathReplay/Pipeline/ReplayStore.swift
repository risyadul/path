import Foundation
import PathCore

struct ReplayLimits: Equatable, Sendable {
  /// Total bytes of queued chunks on disk.
  var maxQueueBytes = 20 * 1024 * 1024
  /// Chunks older than this are deleted unsent.
  var maxAge: TimeInterval = 7 * 24 * 60 * 60
  /// Chunks are cut when their records reach this size; frames are JPEG, so gzip barely
  /// shrinks them and the raw size tracks the compressed size.
  var chunkTargetBytes = 64 * 1024
  /// The wire limit before compression.
  var maxChunkBytes = 1024 * 1024
  var maxChunkDuration: TimeInterval = 30
  /// How long an over-budget capture verdict keeps replay off for one app build.
  var overBudgetVerdictDuration: TimeInterval = 7 * 24 * 60 * 60
}

/// What capture measured on this device, kept across launches for one app build
/// (`CFBundleVersion`): the smoothed `drawHierarchy` cost and the over-budget verdict.
struct ReplayCaptureState: Codable, Equatable, Sendable {
  var appBuild: String
  var drawEstimateNanoseconds: UInt64?
  /// Replay stays off for this build until then.
  var overBudgetUntilMs: Int64?
}

/// One queued chunk file: `{started_at_ms}-{session_id}-{chunk_index}.pb.gz`, so sorting by name
/// sorts by age without reading file timestamps (a Required Reason API).
struct QueuedChunk: Equatable, Sendable {
  var name: String
  var bytes: Int
  var startedAtMs: Int64

  init?(name: String, bytes: Int) {
    guard name.hasSuffix(ReplayStore.chunkSuffix),
      let prefix = name.split(separator: "-").first, let started = Int64(prefix)
    else { return nil }
    self.name = name
    self.bytes = bytes
    startedAtMs = started
  }
}

/// The replay disk queue in `Application Support/com.risyadul.path/replay`: excluded from
/// backup, `completeUntilFirstUserAuthentication` protection, capped by bytes and age, oldest
/// dropped first. Only the pipeline queue touches it.
final class ReplayStore {
  static let directoryName = "replay"
  static let chunkSuffix = ".pb.gz"
  static let consentMarkerName = "replay-opted-in"
  static let chunkIndexName = "chunk-index.json"
  static let captureStateName = "capture-state.json"

  private struct ChunkIndexState: Codable {
    var sessionID: String
    var next: UInt64
  }

  let directory: URL
  private let limits: ReplayLimits
  private(set) var chunks: [QueuedChunk] = []
  private var chunkIndex: ChunkIndexState?

  var totalBytes: Int { chunks.reduce(0) { $0 + $1.bytes } }

  init(parent: URL, limits: ReplayLimits) throws {
    directory = parent.appendingPathComponent(Self.directoryName, isDirectory: true)
    self.limits = limits
    try Self.prepare(directory)
    let names = try FileManager.default.contentsOfDirectory(
      at: directory, includingPropertiesForKeys: [.fileSizeKey], options: [.skipsHiddenFiles])
    chunks =
      names.compactMap { url in
        let size = (try? url.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0
        return QueuedChunk(name: url.lastPathComponent, bytes: size)
      }
      .sorted { $0.name < $1.name }
    if let data = try? Data(contentsOf: url(Self.chunkIndexName)) {
      chunkIndex = try? JSONDecoder().decode(ChunkIndexState.self, from: data)
    }
  }

  // MARK: Consent

  var isReplayOptedIn: Bool {
    FileManager.default.fileExists(atPath: url(Self.consentMarkerName).path)
  }

  func setReplayOptedIn(_ isOptedIn: Bool) throws {
    let path = url(Self.consentMarkerName).path
    if isOptedIn {
      guard FileManager.default.createFile(atPath: path, contents: Data()) else {
        throw CocoaError(.fileWriteUnknown)
      }
    } else if FileManager.default.fileExists(atPath: path) {
      try FileManager.default.removeItem(atPath: path)
    }
  }

  // MARK: Capture state

  /// Kept when chunks are deleted: it describes the device and build, not the user.
  func readCaptureState() -> ReplayCaptureState? {
    guard let data = try? Data(contentsOf: url(Self.captureStateName)) else { return nil }
    return try? JSONDecoder().decode(ReplayCaptureState.self, from: data)
  }

  func writeCaptureState(_ state: ReplayCaptureState) throws {
    try write(JSONEncoder().encode(state), to: Self.captureStateName)
  }

  // MARK: Chunks

  /// The next index for `sessionID`, starting at 0 for a new session. Persisted, so a session
  /// that spans launches never reuses an index (the collector replaces chunks by index).
  func takeChunkIndex(for sessionID: String) throws -> UInt64 {
    let next = chunkIndex?.sessionID == sessionID ? chunkIndex?.next ?? 0 : 0
    let state = ChunkIndexState(sessionID: sessionID, next: next + 1)
    try write(JSONEncoder().encode(state), to: Self.chunkIndexName)
    chunkIndex = state
    return next
  }

  /// Writes a gzipped chunk, then enforces the caps. Returns how many chunks were dropped.
  @discardableResult
  func append(_ body: Data, startedAtMs: Int64, sessionID: String, chunkIndex: UInt64, now: Date)
    throws -> Int
  {
    let started = String(format: "%013lld", max(0, startedAtMs))
    let index = String(format: "%08llu", chunkIndex)
    let name = "\(started)-\(sessionID)-\(index)\(Self.chunkSuffix)"
    try write(body, to: name)
    chunks.removeAll { $0.name == name }
    if let chunk = QueuedChunk(name: name, bytes: body.count) {
      chunks.append(chunk)
      chunks.sort { $0.name < $1.name }
    }
    return enforceCaps(now: now)
  }

  func read(_ chunk: QueuedChunk) throws -> Data {
    try Data(contentsOf: url(chunk.name))
  }

  func delete(_ chunk: QueuedChunk) {
    try? FileManager.default.removeItem(at: url(chunk.name))
    chunks.removeAll { $0.name == chunk.name }
  }

  /// Deletes every queued chunk and the chunk index; consent is kept.
  func deleteAll() {
    for chunk in chunks {
      try? FileManager.default.removeItem(at: url(chunk.name))
    }
    chunks = []
    try? FileManager.default.removeItem(at: url(Self.chunkIndexName))
    chunkIndex = nil
  }

  /// Drops chunks past the age cap, then the oldest until the byte cap holds.
  @discardableResult
  func enforceCaps(now: Date) -> Int {
    let cutoff = Int64((now.timeIntervalSince1970 - limits.maxAge) * 1000)
    var dropped = 0
    for chunk in chunks where chunk.startedAtMs < cutoff {
      delete(chunk)
      dropped += 1
    }
    var total = totalBytes
    while total > limits.maxQueueBytes, let oldest = chunks.first {
      total -= oldest.bytes
      delete(oldest)
      dropped += 1
    }
    return dropped
  }

  private func url(_ name: String) -> URL {
    directory.appendingPathComponent(name)
  }

  private func write(_ data: Data, to name: String) throws {
    #if os(macOS)
      try data.write(to: url(name), options: [.atomic])
    #else
      try data.write(
        to: url(name), options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
    #endif
  }

  private static func prepare(_ directory: URL) throws {
    var directory = directory
    try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
    var values = URLResourceValues()
    values.isExcludedFromBackup = true
    try directory.setResourceValues(values)
    #if !os(macOS)
      try? FileManager.default.setAttributes(
        [.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication],
        ofItemAtPath: directory.path)
    #endif
  }
}
