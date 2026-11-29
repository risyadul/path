import Foundation
import PathCore

/// Everything replay does off the main thread: gating, mask painting, JPEG encoding, chunking,
/// the disk queue and uploads. Every stored property below `queue` is confined to `queue`, a
/// serial background queue; the main thread only hands over captures and never waits.
final class ReplayPipeline: @unchecked Sendable {
  struct Callbacks: Sendable {
    /// The recording decision changed.
    var decision: @MainActor @Sendable (ReplayDecision) -> Void = { _ in }
    /// An analytics screen event was recorded, so the screen probably changed.
    var screenChanged: @MainActor @Sendable () -> Void = {}
  }

  let queue = DispatchQueue(label: "com.risyadul.path.replay", qos: .utility)
  private let environment: ReplayEnvironment
  private let callbacks: Callbacks

  // MARK: Queue-confined state

  private var store: ReplayStore?
  private var pendingConsent: Bool?
  private var switches = ReplayGate.Switches()
  private var host: ReplayHostState?
  private var decision = ReplayDecision.off(.notConfigured)
  private var publishedDecision: ReplayDecision?
  private var chunk: OpenChunk?
  private var lastViewport: ReplayViewport?
  private var lastFrameHash: UInt64?
  /// The last frame recorded was a secure-screen placeholder; repeats are not recorded.
  private var lastWasSecure = false
  private var appliedConfig: RemoteConfig?
  private var captureState: ReplayCaptureState?
  /// The draw estimate on disk when the store opened, handed to the recorder.
  private var launchDrawEstimate: (appBuild: String, nanoseconds: UInt64)?
  /// The latest draw estimate the recorder reported, written with the next chunk.
  private var reportedDrawEstimate: UInt64?
  private var isOverBudgetForProcess = false
  private var chunkTimer: DispatchSourceTimer?
  private var refreshTimer: DispatchSourceTimer?
  private var pendingFinalizations = 0
  private var afterFinalizations: [() -> Void] = []
  private var isUploading = false
  private var inFlightTask: URLSessionDataTask?
  private var isUploadPausedForProcess = false
  private var retryTimer: DispatchSourceTimer?
  private var backoff = Backoff()
  private var uploadCompletions: [@Sendable () -> Void] = []
  private var urlSessionStorage: URLSession?
  private(set) var stats = ReplayStats()
  private var log: PathLog

  private struct OpenChunk {
    var sessionID: String
    var anonymousID: String
    var records: [ReplayRecord] = []
    var bytes = 0
    var hasViewport = false
    var hasTouches = false
  }

  init(environment: ReplayEnvironment, callbacks: Callbacks = Callbacks()) {
    self.environment = environment
    self.callbacks = callbacks
    log = environment.log
  }

  func setDebugLogging(_ isEnabled: Bool) {
    queue.async { [self] in log = PathLog(isEnabled: isEnabled) }
  }

  // MARK: Inputs (any thread)

  func start() {
    queue.async { [self] in
      openStoreIfNeeded()
      environment.host.setEventObserver { [weak self] event in
        guard let self else { return }
        self.queue.async { self.eventRecorded(event) }
      }
      startRefreshTimer()
      refresh()
    }
  }

  func refresh() {
    environment.host.readState(touchingSessionAt: nil) { [weak self] state in
      guard let self else { return }
      self.queue.async { self.apply(state) }
    }
  }

  func setReplayConsent(_ isOptedIn: Bool) {
    queue.async { [self] in
      switches.isReplayOptedIn = isOptedIn
      if !isOptedIn { discardEverything() }
      if let store {
        do {
          try store.setReplayOptedIn(isOptedIn)
        } catch {
          pendingConsent = isOptedIn
          log.debug("Could not persist replay consent (\(type(of: error)))")
        }
      } else {
        // Written when the store opens; until then this process uses it as is.
        pendingConsent = isOptedIn
        openStoreIfNeeded()
      }
      log.debug(isOptedIn ? "Replay opted in" : "Replay opted out; queue deleted")
      updateDecision()
      if isOptedIn { refresh() }
    }
  }

  /// `done` runs on the main thread once the pipeline no longer uses the bitmap.
  func submit(_ frame: CapturedFrame, done: @escaping @MainActor @Sendable () -> Void) {
    queue.async { [self] in
      process(frame)
      DispatchQueue.main.async { MainActor.assumeIsolated { done() } }
    }
  }

  /// The screen must not be captured: records an empty frame (`IMAGE_FORMAT_UNSPECIFIED`) that
  /// players show as a hidden screen, once until a real frame follows.
  func submitSecurePlaceholder(timestampMs: Int64, viewport: ReplayViewport) {
    queue.async { [self] in
      guard decision.settings != nil, !lastWasSecure else { return }
      lastWasSecure = true
      lastFrameHash = nil
      stats.securePlaceholders += 1
      setViewport(viewport)
      append(
        ReplayRecord(
          timestampMs: timestampMs,
          kind: .frame(
            ReplayFrame(image: Data(), format: .unspecified, widthPx: 0, heightPx: 0, pxPerPoint: 0)
          )))
    }
  }

  func append(_ records: [ReplayRecord]) {
    guard !records.isEmpty else { return }
    queue.async { [self] in
      for record in records { append(record) }
    }
  }

  /// The recorder's smoothed `drawHierarchy` cost, kept for the next launch of this build.
  func reportDrawCost(nanoseconds: UInt64) {
    queue.async { [self] in reportedDrawEstimate = nanoseconds }
  }

  /// A capture did not fit the main-thread budget: replay stops for this process and, through
  /// the capture state file, for this app build for `overBudgetVerdictDuration`.
  func markOverBudget(drawEstimateNanoseconds: UInt64?) {
    queue.async { [self] in
      isOverBudgetForProcess = true
      if let drawEstimateNanoseconds { reportedDrawEstimate = drawEstimateNanoseconds }
      stats.disabledReason = ReplayOffReason.overBudget.rawValue
      log.fault("Replay off: captures exceed the main-thread budget on this device")
      if let store, let host {
        let until =
          Self.milliseconds(environment.now())
          + Int64(environment.limits.overBudgetVerdictDuration * 1000)
        let state = ReplayCaptureState(
          appBuild: host.context.appBuild,
          drawEstimateNanoseconds: reportedDrawEstimate,
          overBudgetUntilMs: until)
        do {
          try store.writeCaptureState(state)
          captureState = state
        } catch {
          storageFailed(error)
        }
      }
      closeChunk()
      updateDecision()
    }
  }

  /// Self-protection: no more recording for the current session.
  func disableForSession(reason: String) {
    queue.async { [self] in
      guard let sessionID = decision.settings?.sessionID else { return }
      switches.disabledSessionID = sessionID
      stats.disabledReason = reason
      log.fault("Replay disabled for this session: \(reason)")
      closeChunk()
      updateDecision()
    }
  }

  func enterForeground() {
    queue.async { [self] in
      startRefreshTimer()
      refresh()
    }
  }

  /// Closes the open chunk and tries one upload pass; `done` runs on the pipeline queue.
  func enterBackground(done: @escaping @Sendable () -> Void) {
    queue.async { [self] in
      refreshTimer?.cancel()
      refreshTimer = nil
      closeChunk()
      afterPendingFinalizations { [self] in requestUpload(completion: done) }
    }
  }

  // MARK: Engine state

  private func apply(_ state: ReplayHostState) {
    host = state
    openStoreIfNeeded()
    if state.isConfigured, !state.isOptedIn || state.isTripped {
      // Analytics opt-out deletes unsent replay as well; a tripped SDK keeps nothing open.
      if !state.isOptedIn { discardEverything() } else { dropOpenChunk() }
    }
    if appliedConfig != state.config {
      appliedConfig = state.config
      let fallbacks = MaskRuleSet(config: state.config).fallbackCount
      if fallbacks > 0 {
        stats.maskingRuleFallbacks += fallbacks
        log.debug("path.config.masking_rule_fallback +\(fallbacks)")
      }
    }
    updateDecision()
    requestUpload()
  }

  private func eventRecorded(_ event: RecordedEvent) {
    guard let settings = decision.settings, event.sessionID == settings.sessionID,
      event.anonymousID == chunk?.anonymousID ?? host?.anonymousID
    else {
      // A new session or identity: re-read the state, which re-decides sampling.
      if host?.sessionID != event.sessionID || host?.anonymousID != event.anonymousID {
        refresh()
      }
      return
    }
    let time = Self.milliseconds(event.date)
    append(
      ReplayRecord(
        timestampMs: time, kind: .event(eventID: event.eventID, name: event.name, type: event.type))
    )
    if event.type == "screen" {
      let seq = UInt64(max(0, event.screenSeq))
      append(ReplayRecord(timestampMs: time, kind: .screen(name: event.screenName, seq: seq)))
      let screenChanged = callbacks.screenChanged
      DispatchQueue.main.async { MainActor.assumeIsolated { screenChanged() } }
    }
  }

  private func updateDecision() {
    switches.isOverBudget = isOverBudgetForProcess || isOverBudgetForBuild
    let build = host?.context.appBuild
    let estimate = launchDrawEstimate.flatMap { $0.appBuild == build ? $0.nanoseconds : nil }
    let next: ReplayDecision =
      store == nil
      ? .off(.notConfigured)
      : ReplayGate.decide(host: host, switches: switches, drawEstimateNanoseconds: estimate)
    if next.settings?.sessionID != decision.settings?.sessionID {
      closeChunk()
      lastFrameHash = nil
      lastWasSecure = false
    }
    decision = next
    guard next != publishedDecision else { return }
    publishedDecision = next
    if case .off(let reason) = next {
      log.debug("Replay off: \(reason.rawValue)")
    } else {
      log.debug("Replay recording")
    }
    let callback = callbacks.decision
    DispatchQueue.main.async { MainActor.assumeIsolated { callback(next) } }
  }

  private var isOverBudgetForBuild: Bool {
    guard let captureState, let host, captureState.appBuild == host.context.appBuild,
      let until = captureState.overBudgetUntilMs
    else { return false }
    return Self.milliseconds(environment.now()) < until
  }

  /// Writes the latest draw estimate, keeping a verdict for the same build.
  private func persistDrawEstimate() {
    guard let store, let host, let estimate = reportedDrawEstimate,
      estimate != captureState?.drawEstimateNanoseconds
    else { return }
    var state = ReplayCaptureState(appBuild: host.context.appBuild)
    if captureState?.appBuild == state.appBuild {
      state.overBudgetUntilMs = captureState?.overBudgetUntilMs
    }
    state.drawEstimateNanoseconds = estimate
    do {
      try store.writeCaptureState(state)
      captureState = state
    } catch {
      storageFailed(error)
    }
  }

  // MARK: Frames and records

  private func process(_ frame: CapturedFrame) {
    guard let settings = decision.settings else { return }
    stats.framesReceived += 1
    FrameEncoder.paintMasks(frame.masks, into: frame.bitmap)
    let hash = FrameEncoder.hash(frame.bitmap)
    if let hash, hash == lastFrameHash, frame.viewport == lastViewport {
      stats.framesDeduplicated += 1
      return
    }
    guard let image = FrameEncoder.jpeg(frame.bitmap, quality: settings.jpegQuality),
      image.count + 1024 <= environment.limits.maxChunkBytes
    else {
      stats.framesDropped += 1
      return
    }
    lastFrameHash = hash
    lastWasSecure = false
    stats.framesEncoded += 1
    setViewport(frame.viewport)
    let record = ReplayFrame(
      image: image, format: .jpeg, widthPx: UInt32(frame.bitmap.widthPx),
      heightPx: UInt32(frame.bitmap.heightPx), pxPerPoint: frame.pxPerPoint)
    append(ReplayRecord(timestampMs: frame.timestampMs, kind: .frame(record)))
  }

  private func setViewport(_ viewport: ReplayViewport) {
    guard viewport != lastViewport else { return }
    lastViewport = viewport
    chunk?.hasViewport = false
  }

  private func append(_ record: ReplayRecord) {
    guard let settings = decision.settings, let host else { return }
    let size = record.estimatedSize
    if let open = chunk, open.bytes + size > environment.limits.maxChunkBytes - 4096 {
      closeChunk()
    }
    if chunk == nil {
      chunk = OpenChunk(sessionID: settings.sessionID, anonymousID: host.anonymousID)
      startChunkTimer()
    }
    if chunk?.hasViewport == false, let lastViewport {
      // Emitted at the start of a chunk and whenever the window size changes.
      chunk?.records.append(
        ReplayRecord(timestampMs: record.timestampMs, kind: .viewport(lastViewport)))
      chunk?.bytes += 40
      chunk?.hasViewport = true
    }
    if case .touch = record.kind { chunk?.hasTouches = true }
    chunk?.records.append(record)
    chunk?.bytes += size
    if let bytes = chunk?.bytes, bytes >= environment.limits.chunkTargetBytes {
      closeChunk()
    }
  }

  // MARK: Chunks

  private func closeChunk() {
    chunkTimer?.cancel()
    chunkTimer = nil
    persistDrawEstimate()
    guard let open = chunk else { return }
    chunk = nil
    guard !open.records.isEmpty else { return }
    let records = open.records.enumerated()
      .sorted { ($0.element.timestampMs, $0.offset) < ($1.element.timestampMs, $1.offset) }
      .map(\.element)
    let end = records.last?.timestampMs ?? 0
    // Only user input counts as session activity, so a screen that keeps redrawing on its own
    // does not keep an analytics session alive.
    let activity = open.hasTouches ? Date(timeIntervalSince1970: Double(end) / 1000) : nil
    pendingFinalizations += 1
    environment.host.readState(touchingSessionAt: activity) { [weak self] state in
      guard let self else { return }
      self.queue.async { self.finalize(open, records: records, state: state) }
    }
  }

  private func finalize(_ open: OpenChunk, records: [ReplayRecord], state: ReplayHostState) {
    defer {
      pendingFinalizations -= 1
      if pendingFinalizations == 0 {
        let pending = afterFinalizations
        afterFinalizations = []
        for body in pending { body() }
      }
    }
    host = state
    guard let store, state.isOptedIn, !state.isTripped, switches.isReplayOptedIn,
      state.sessionID == open.sessionID, state.anonymousID == open.anonymousID
    else {
      // The user changed (reset or identify), opted out, or the session ended meanwhile: these
      // records must not be attributed to anyone else.
      stats.chunksDiscarded += 1
      return
    }
    let replayChunk = ReplayChunk(
      sessionID: open.sessionID, anonymousID: open.anonymousID, userID: state.userID ?? "",
      chunkIndex: 0, startedAtMs: records.first?.timestampMs ?? 0,
      endedAtMs: records.last?.timestampMs ?? 0, context: state.context, records: records)
    do {
      var indexed = replayChunk
      indexed.chunkIndex = try store.takeChunkIndex(for: open.sessionID)
      let body = try Gzip.compress(indexed.encoded())
      let dropped = try store.append(
        body, startedAtMs: indexed.startedAtMs, sessionID: indexed.sessionID,
        chunkIndex: indexed.chunkIndex, now: environment.now())
      stats.chunksWritten += 1
      stats.chunksDroppedByCaps += dropped
      log.debug(
        "Queued replay chunk \(indexed.chunkIndex) (\(records.count) records, \(body.count) B)")
      requestUpload()
    } catch {
      storageFailed(error)
    }
  }

  private func afterPendingFinalizations(_ body: @escaping () -> Void) {
    if pendingFinalizations == 0 {
      body()
    } else {
      afterFinalizations.append(body)
    }
  }

  private func dropOpenChunk() {
    chunkTimer?.cancel()
    chunkTimer = nil
    chunk = nil
  }

  private func discardEverything() {
    dropOpenChunk()
    lastFrameHash = nil
    lastWasSecure = false
    cancelRetry()
    // The chunk being sent was deleted with the rest; stop sending what is left of it.
    inFlightTask?.cancel()
    store?.deleteAll()
  }

  // MARK: Storage

  private func openStoreIfNeeded() {
    guard store == nil else { return }
    do {
      let opened = try ReplayStore(
        parent: environment.storageDirectory(), limits: environment.limits)
      if let pendingConsent {
        if !pendingConsent { opened.deleteAll() }
        switches.isReplayOptedIn = pendingConsent
        do {
          try opened.setReplayOptedIn(pendingConsent)
          self.pendingConsent = nil
        } catch {
          log.debug("Could not persist replay consent (\(type(of: error)))")
        }
      } else {
        switches.isReplayOptedIn = opened.isReplayOptedIn
      }
      store = opened
      captureState = opened.readCaptureState()
      if let captureState, let estimate = captureState.drawEstimateNanoseconds {
        launchDrawEstimate = (captureState.appBuild, estimate)
      }
      stats.chunksDroppedByCaps += opened.enforceCaps(now: environment.now())
    } catch {
      // Before the first unlock the files are unreadable; the next refresh tries again.
      log.debug("Replay storage unavailable (\(type(of: error)))")
    }
  }

  /// Handled here, never by the process-wide kill switch: replay stops for the current session
  /// and the next session tries the disk again. Analytics is unaffected.
  private func storageFailed(_ error: any Error) {
    stats.storageFailures += 1
    stats.disabledReason = "storage_failure"
    log.fault("Replay disabled for this session after a storage error (\(type(of: error)))")
    dropOpenChunk()
    if let sessionID = decision.settings?.sessionID ?? host?.sessionID {
      switches.disabledSessionID = sessionID
    }
    updateDecision()
  }

  // MARK: Timers

  private func startChunkTimer() {
    chunkTimer?.cancel()
    let timer = DispatchSource.makeTimerSource(queue: queue)
    timer.schedule(
      deadline: .now() + environment.limits.maxChunkDuration, leeway: .seconds(1))
    timer.setEventHandler { [weak self] in self?.closeChunk() }
    timer.resume()
    chunkTimer = timer
  }

  private func startRefreshTimer() {
    guard refreshTimer == nil, let interval = environment.refreshInterval else { return }
    let timer = DispatchSource.makeTimerSource(queue: queue)
    timer.schedule(deadline: .now() + interval, repeating: interval, leeway: .seconds(2))
    timer.setEventHandler { [weak self] in self?.refresh() }
    timer.resume()
    refreshTimer = timer
  }

  // MARK: Upload

  private var canUpload: Bool {
    store != nil && !isUploadPausedForProcess
      && ReplayGate.canUpload(host: host, switches: switches)
  }

  private var urlSession: URLSession {
    if let urlSessionStorage { return urlSessionStorage }
    let session = environment.makeURLSession()
    urlSessionStorage = session
    return session
  }

  /// Uploads queued chunks now; `completion` runs on the pipeline queue once the pass stops.
  func uploadNow(completion: (@Sendable () -> Void)? = nil) {
    queue.async { [self] in requestUpload(completion: completion) }
  }

  /// Uploads queued chunks oldest first; `completion` runs once the pass stops.
  private func requestUpload(completion: (@Sendable () -> Void)? = nil) {
    if let completion { uploadCompletions.append(completion) }
    guard canUpload, retryTimer == nil else { return completeUploads() }
    guard !isUploading else { return }
    sendNextChunk()
  }

  /// Reads the engine state again before each chunk: the cached state can be a refresh old,
  /// and a chunk must not leave after the user opted out.
  private func sendNextChunk() {
    guard canUpload, retryTimer == nil, store?.chunks.isEmpty == false else {
      return completeUploads()
    }
    isUploading = true
    environment.host.readState(touchingSessionAt: nil) { [weak self] state in
      guard let self else { return }
      self.queue.async { self.send(afterReading: state) }
    }
  }

  private func send(afterReading state: ReplayHostState) {
    isUploading = false
    host = state
    if state.isConfigured, !state.isOptedIn {
      discardEverything()
      updateDecision()
    }
    guard canUpload, retryTimer == nil, let store, let endpoint = state.endpoint,
      let writeKey = state.writeKey
    else { return completeUploads() }
    stats.chunksDroppedByCaps += store.enforceCaps(now: environment.now())
    guard let next = store.chunks.first else { return completeUploads() }
    let body: Data
    do {
      body = try store.read(next)
    } catch {
      store.delete(next)
      return sendNextChunk()
    }
    let request = ReplayUpload.request(endpoint: endpoint, writeKey: writeKey, gzippedBody: body)
    isUploading = true
    let task = urlSession.dataTask(with: request) { [weak self] _, response, error in
      guard let self else { return }
      self.queue.async {
        let outcome: ReplayUpload.Outcome
        if error == nil, let response = response as? HTTPURLResponse {
          outcome = ReplayUpload.classify(
            status: response.statusCode,
            retryAfterHeader: response.value(forHTTPHeaderField: "Retry-After"),
            now: self.environment.now())
        } else {
          outcome = .networkError
        }
        self.finishUpload(next, outcome: outcome)
      }
    }
    inFlightTask = task
    task.resume()
  }

  private func finishUpload(_ chunk: QueuedChunk, outcome: ReplayUpload.Outcome) {
    isUploading = false
    inFlightTask = nil
    switch outcome {
    case .delivered:
      store?.delete(chunk)
      stats.chunksUploaded += 1
      backoff.reset()
      sendNextChunk()
    case .rejected(let status):
      log.debug("Dropped a replay chunk rejected with HTTP \(status)")
      store?.delete(chunk)
      stats.chunksRejected += 1
      sendNextChunk()
    case .retryLater(let retryAfter):
      scheduleRetry(retryAfter: retryAfter)
    case .networkError:
      scheduleRetry(retryAfter: nil)
    case .misconfigured(let status):
      log.fault("Replay uploads paused for this process after HTTP \(status)")
      isUploadPausedForProcess = true
      completeUploads()
    }
  }

  private func scheduleRetry(retryAfter: TimeInterval?) {
    let delay = backoff.nextDelay(retryAfter: retryAfter, jitter: environment.jitter)
    cancelRetry()
    let timer = DispatchSource.makeTimerSource(queue: queue)
    timer.schedule(deadline: .now() + delay, leeway: .milliseconds(100))
    timer.setEventHandler { [weak self] in
      guard let self else { return }
      self.retryTimer = nil
      self.requestUpload()
    }
    retryTimer = timer
    timer.resume()
    completeUploads()
  }

  private func cancelRetry() {
    retryTimer?.cancel()
    retryTimer = nil
  }

  private func completeUploads() {
    guard !isUploading, !uploadCompletions.isEmpty else { return }
    let completions = uploadCompletions
    uploadCompletions = []
    for completion in completions { completion() }
  }

  // MARK: Helpers

  static func milliseconds(_ date: Date) -> Int64 {
    Int64((date.timeIntervalSince1970 * 1000).rounded(.down))
  }
}

extension ReplayPipeline {
  /// Runs `body` on the pipeline queue after everything submitted so far. Tests only.
  func inspect<Value>(_ body: (ReplayPipeline) throws -> Value) rethrows -> Value {
    try queue.sync { try body(self) }
  }

  var currentDecision: ReplayDecision { decision }
  var queuedChunks: [QueuedChunk] { store?.chunks ?? [] }
  var storeDirectory: URL? { store?.directory }
  var isRetryScheduled: Bool { retryTimer != nil }
  var lastBackoffAttempt: Int { backoff.attempt }

  func closeChunkForTesting() { closeChunk() }
}
