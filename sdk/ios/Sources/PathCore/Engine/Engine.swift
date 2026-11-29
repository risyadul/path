import Foundation

/// The SDK core. Every stored property below `queue` is confined to `queue`, a single serial
/// background queue: callers only capture a timestamp and an immutable value snapshot, then hand
/// off without waiting. All disk, network and encoding work happens on `queue`.
package final class Engine: @unchecked Sendable {
  package static let shared = Engine(environment: .live)

  static let maxPendingCommands = 1000
  static let maxBatchEvents = 50
  /// Below the collector's 2.5 MB uncompressed limit, leaving room for the envelope.
  static let maxBatchBytes = 2_400_000
  static let maxEventBytes = 1_000_000
  static let configRefreshInterval: TimeInterval = 60 * 60
  static let stateKey = "state"

  let environment: EngineEnvironment
  let queue = DispatchQueue(label: "com.risyadul.path.core", qos: .utility)
  /// Count `track`/`screen` calls and other bounded calls waiting on `queue`, up to
  /// `maxPendingCommands` each. `wait(timeout: .now())` never blocks; over the cap a call is
  /// dropped instead of growing memory or stalling the caller.
  private let pendingEvents = DispatchSemaphore(value: Engine.maxPendingCommands)
  private let pendingControls = DispatchSemaphore(value: Engine.maxPendingCommands)
  private let droppedCalls = DroppedCallCounter()

  // MARK: Queue-confined state

  var configuration: SetupRequest?
  /// A validated setup waiting for storage to become readable.
  var deferredSetup: SetupRequest?
  var deferredCommands: [(Command, Date)] = []
  var store: EventStore?
  var state = PathState.fresh(at: Date(timeIntervalSince1970: 0))
  /// Replaced in `setUp`; the placeholder keeps `init` cheap on the caller's thread.
  var builder = EventBuilder(context: .placeholder)
  var log = PathLog(isEnabled: false)
  var isTripped = false
  var isRemotelyDisabled = false
  /// Set after the collector rejects the write key or endpoint; lasts for the process.
  var isUploadPaused = false
  var remoteConfig = RemoteConfig()
  var isActive = true
  var flushTimer: DispatchSourceTimer?
  var retryTimer: DispatchSourceTimer?
  var isUploading = false
  var backoff = Backoff()
  var batchLimit = Engine.maxBatchEvents
  var lastFailureWasNetwork = false
  /// The most recent backoff delay, exposed for tests.
  var lastRetryDelay: TimeInterval?
  var flushCompletions: [@Sendable (Bool) -> Void] = []
  var isFetchingConfig = false
  var lastConfigFetch: Date?
  var networkMonitor: NetworkMonitor?
  var wasNetworkSatisfied: Bool?
  var lifecycle: AppLifecycle?
  /// Set by `PathReplay` to put queued events on the replay timeline.
  var recordedEventObserver: (@Sendable (RecordedEvent) -> Void)?
  let encoder: JSONEncoder = {
    let encoder = JSONEncoder()
    encoder.outputFormatting = [.withoutEscapingSlashes]
    return encoder
  }()
  private var urlSessionStorage: URLSession?

  package init(environment: EngineEnvironment) {
    self.environment = environment
  }

  /// Safe to call from any thread, including the main thread: never blocks.
  package func submit(_ command: Command) {
    let date = environment.now()
    let gate: DispatchSemaphore?
    switch command.admission {
    case .event: gate = pendingEvents
    case .control: gate = pendingControls
    case .always: gate = nil
    }
    if let gate, gate.wait(timeout: .now()) != .success {
      droppedCalls.increment()
      return
    }
    queue.async { [self] in
      defer { gate?.signal() }
      perform(command, at: date)
      if let dropped = droppedCalls.takeUnreported() {
        log.debug("Dropped \(dropped) calls while the SDK queue was full")
      }
    }
  }

  /// Calls dropped at the caller because the queue was full, since launch.
  package var droppedCallCount: Int { droppedCalls.total }

  var urlSession: URLSession {
    if let urlSessionStorage { return urlSessionStorage }
    let session = environment.makeURLSession()
    urlSessionStorage = session
    return session
  }

  var isCapturing: Bool { state.isOptedIn && !isRemotelyDisabled }

  var canUpload: Bool {
    configuration != nil && store != nil && isCapturing && !isTripped && !isUploadPaused
  }

  // MARK: Commands

  func perform(_ command: Command, at date: Date) {
    guard !isTripped else {
      switch command {
      case .background(let done): done()
      case .optOut: optOutAfterTrip()
      default: break
      }
      return
    }
    do {
      try handle(command, at: date)
    } catch {
      trip(error)
    }
  }

  private func handle(_ command: Command, at date: Date) throws {
    // Written first, before setup or storage can fail, so consent survives either.
    if case .optOut = command { setOptOutMarker(true) }
    if case .setup(let request) = command {
      return try setUp(request, at: date)
    }
    if case .screenMetrics(let metrics) = command {
      deferredSetup?.screen = metrics
      builder.context.screen = .init(
        width: metrics.width, height: metrics.height, density: metrics.density)
      return
    }
    if deferredSetup != nil {
      return try deferWhileStorageIsUnavailable(command, at: date)
    }
    guard let store else {
      if case .background(let done) = command { done() }
      log.debug("Ignored a call made before Path.setup")
      return
    }
    try handleConfigured(command, store: store, at: date)
  }

  func handleConfigured(_ command: Command, store: EventStore, at date: Date) throws {
    switch command {
    case .setup, .screenMetrics, .protectedDataAvailable:
      break
    case .track(let name, let properties):
      guard isCapturing else { return }
      try enqueue(builder.track(name, properties: properties, at: date, state: &state), at: date)
    case .screen(let name, let properties):
      guard isCapturing else {
        // Later events still carry the right screen once capture resumes.
        if builder.enterScreen(name, state: &state) { try saveState() }
        return
      }
      try enqueue(builder.screen(name, properties: properties, at: date, state: &state), at: date)
    case .autocapture(let properties, let element):
      guard isCapturing, let element = element() else { return }
      try enqueue(
        builder.autocapture(element, properties: properties, at: date, state: &state), at: date)
    case .networkError(let network, let properties):
      guard isCapturing else { return }
      try enqueue(
        builder.networkError(network, properties: properties, at: date, state: &state), at: date)
    case .identify(let userID, let traits):
      let event = builder.identify(userID, traits: traits, at: date, state: &state)
      try recordIdentityChange(event, at: date)
    case .alias(let userID, let previousID):
      // Only links identities, so there is nothing to keep while opted out.
      guard isCapturing else { return }
      try enqueue(
        builder.alias(userID, previousID: previousID, at: date, state: &state), at: date)
    case .reset:
      state.reset(at: date)
      try saveState()
    case .register(let properties):
      let merged = state.superProperties.merging(Truncation.properties(properties)) { $1 }
      state.superProperties = Truncation.properties(merged)
      try saveState()
    case .unregister(let name):
      state.superProperties[Truncation.string(name)] = nil
      try saveState()
    case .optIn:
      try setOptedIn(true, store: store)
    case .optOut:
      try setOptedIn(false, store: store)
    case .flush:
      requestFlush()
    case .foreground:
      try enterForeground(at: date)
    case .background(let done):
      isActive = false
      updateFlushTimer()
      requestFlush { _ in done() }
    }
  }

  /// Trips the kill switch on the SDK queue; safe to call from any thread.
  func tripAsync(_ error: any Error) {
    queue.async { [self] in trip(error) }
  }

  private func enqueue(_ event: WireEvent?, at date: Date) throws {
    guard let event, let store else { return }
    let payload = try encoder.encode(event)
    guard payload.count <= Self.maxEventBytes else {
      log.debug("Dropped a \(event.type.rawValue) event larger than 1 MB")
      return
    }
    try store.transaction {
      try store.append(payload, createdAt: date)
      try saveState()
    }
    notifyRecorded(event, at: date)
    let dropped = try store.enforceCaps()
    if dropped > 0 {
      log.debug("Queue full: dropped the \(dropped) oldest events")
    }
    log.debug("Queued a \(event.type.rawValue) event (\(store.count) pending)")
    if store.count >= Self.maxBatchEvents {
      requestFlush()
    }
  }

  /// Identity is updated even while opted out so later events carry it; no event is sent then.
  private func recordIdentityChange(_ event: WireEvent?, at date: Date) throws {
    if isCapturing {
      try enqueue(event, at: date)
    } else {
      try saveState()
    }
  }

  func saveState() throws {
    try store?.setValue(encoder.encode(state), forKey: Self.stateKey)
  }

  private func setOptedIn(_ isOptedIn: Bool, store: EventStore) throws {
    if isOptedIn { setOptOutMarker(false) }
    state.isOptedIn = isOptedIn
    try saveState()
    if isOptedIn {
      log.debug("Opted in")
      fetchConfigIfNeeded(force: true)
    } else {
      // Opting out discards everything not yet delivered.
      try store.deleteAllEvents()
      cancelRetry()
      log.debug("Opted out; queue deleted")
    }
    updateFlushTimer()
    if !isOptedIn { completeFlush(success: false) }
  }

  private func enterForeground(at date: Date) throws {
    isActive = true
    if isCapturing {
      if state.session.touch(at: date).didRotate {
        state.screen.startSession()
      }
      try saveState()
    }
    updateFlushTimer()
    fetchConfigIfNeeded(force: false)
    requestFlush()
  }

  /// Best effort, so it never trips the kill switch: a marker that cannot be written leaves
  /// the opt-out in the database, and a marker that cannot be removed keeps the user opted out.
  func setOptOutMarker(_ isPresent: Bool) {
    do {
      try StorageLocation.setOptOutMarker(isPresent, in: environment.storageDirectory())
    } catch {
      log.debug("Could not update the opt-out marker (\(type(of: error)))")
    }
  }

  // MARK: Kill switch

  /// Keeps the opt-out marker, so consent survives the fresh database.
  private func discardDamagedDatabase() {
    store?.close()
    store = nil
    guard let directory = try? environment.storageDirectory() else { return }
    StorageLocation.deleteDatabase(in: directory)
    log.fault("Deleted a damaged Path database")
  }

  /// Opting out still works after the kill switch: whatever storage still accepts is updated.
  private func optOutAfterTrip() {
    setOptOutMarker(true)
    state.isOptedIn = false
    try? saveState()
    try? store?.deleteAllEvents()
    log.debug("Opted out after the kill switch")
  }

  /// Any internal error disables the SDK for the rest of the process instead of crashing the
  /// host app. Queued events stay on disk for the next launch, unless SQLite found the database
  /// damaged: then it is deleted, so the next launch starts clean instead of tripping again.
  func trip(_ error: any Error) {
    guard !isTripped else { return }
    isTripped = true
    log.fault("Path disabled for this process after an internal \(type(of: error))")
    if let error = error as? SQLiteError, error.isCorruption {
      discardDamagedDatabase()
    }
    flushTimer?.cancel()
    flushTimer = nil
    cancelRetry()
    networkMonitor = nil
    lifecycle = nil
    completeFlush(success: false)
    if environment.updatesProcessKillSwitch {
      DispatchQueue.main.async {
        MainActor.assumeIsolated { PathKillSwitch.isTripped = true }
      }
    }
  }
}

/// Lock-protected, because calls are dropped on the caller's thread.
private final class DroppedCallCounter: @unchecked Sendable {
  private let lock = NSLock()
  private var count = 0
  private var reported = 0

  var total: Int { lock.withLock { count } }

  func increment() {
    lock.withLock { count += 1 }
  }

  /// The number dropped since the last call, or nil when there are none.
  func takeUnreported() -> Int? {
    lock.withLock {
      guard count > reported else { return nil }
      defer { reported = count }
      return count - reported
    }
  }
}
