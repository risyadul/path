import Foundation

extension Engine {
  func setUp(_ request: SetupRequest, at date: Date) throws {
    guard configuration == nil, deferredSetup == nil else {
      log.debug("Ignored a repeated Path.setup call")
      return
    }
    log = PathLog(isEnabled: request.options.debugLogging)
    guard !request.writeKey.isEmpty else {
      log.fault("Path.setup ignored: the write key is empty")
      return
    }
    guard let scheme = request.endpoint.scheme?.lowercased(), ["https", "http"].contains(scheme)
    else {
      log.fault("Path.setup ignored: the endpoint must be an http(s) URL")
      return
    }
    deferredSetup = request
    try openStorage(at: date)
  }

  /// Finishes a validated setup once the store opens. Storage that cannot be opened yet, for
  /// example before the first unlock after a reboot, defers setup to the next foreground or
  /// protected-data notification; calls made meanwhile wait in memory and replay in order.
  func openStorage(at date: Date) throws {
    guard let request = deferredSetup else { return }
    let store: EventStore
    let isMarkedOptedOut: Bool
    do {
      let directory = try environment.storageDirectory()
      isMarkedOptedOut = StorageLocation.hasOptOutMarker(in: directory)
      store = try StorageLocation.openStore(in: directory, limits: environment.limits)
    } catch {
      log.debug("Storage unavailable (\(type(of: error))); setup deferred")
      startLifecycleObserver()
      return
    }
    deferredSetup = nil
    self.store = store
    configuration = request
    if let saved = try store.value(forKey: Self.stateKey),
      let decoded = try? JSONDecoder().decode(PathState.self, from: saved)
    {
      state = decoded
    } else {
      state = .fresh(at: date)
      try saveState()
    }
    if isMarkedOptedOut, state.isOptedIn {
      // The opt-out reached the marker but not the database.
      state.isOptedIn = false
      try saveState()
      try store.deleteAllEvents()
    }

    builder = EventBuilder(
      context: DeviceContext.make(
        screen: request.screen ?? .unknown, networkType: NetworkMonitor.unknownType))
    let expired = try store.purgeExpired(now: date)
    log.debug("Set up with \(store.count) queued events (\(expired) expired)")
    try replayDeferredCommands(store: store)
    applyCachedConfig()
    startObservers()
    updateFlushTimer()
    if state.isOptedIn {
      fetchConfigIfNeeded(force: true)
      if store.count > 0 { requestFlush() }
    }
  }

  /// Holds a call made while setup waits for storage. Lifecycle calls act immediately instead.
  func deferWhileStorageIsUnavailable(_ command: Command, at date: Date) throws {
    switch command {
    case .foreground, .protectedDataAvailable:
      if case .foreground = command { isActive = true }
      try openStorage(at: date)
    case .background(let done):
      isActive = false
      done()
    default:
      guard deferredCommands.count < Self.maxPendingCommands else {
        log.debug("Dropped a call made while storage was unavailable")
        return
      }
      deferredCommands.append((command, date))
    }
  }

  private func replayDeferredCommands(store: EventStore) throws {
    let commands = deferredCommands
    deferredCommands = []
    for (command, date) in commands {
      try handleConfigured(command, store: store, at: date)
    }
  }

  private func startObservers() {
    if environment.monitorsNetwork {
      networkMonitor = NetworkMonitor(queue: queue) { [weak self] type, isSatisfied in
        self?.networkChanged(type: type, isSatisfied: isSatisfied)
      }
    }
    startLifecycleObserver()
  }

  private func startLifecycleObserver() {
    guard environment.observesLifecycle, lifecycle == nil else { return }
    lifecycle = AppLifecycle(
      onForeground: { [weak self] in self?.submit(.foreground) },
      onBackground: { [weak self] done in
        guard let self else { return done() }
        self.submit(.background(done: done))
      },
      onProtectedDataAvailable: { [weak self] in self?.submit(.protectedDataAvailable) }
    )
  }

  func networkChanged(type: String, isSatisfied: Bool) {
    guard !isTripped else { return }
    builder.context.network.type = Truncation.string(type)
    let regained = wasNetworkSatisfied == false && isSatisfied
    wasNetworkSatisfied = isSatisfied
    guard regained else { return }
    // A server-imposed delay is honoured; a delay caused by being offline is not needed now.
    if lastFailureWasNetwork, retryTimer != nil {
      cancelRetry()
      backoff.reset()
    }
    log.debug("Network regained")
    requestFlush()
  }

  /// Runs the periodic flush only while the app is active and uploads are allowed.
  func updateFlushTimer() {
    let shouldRun = canUpload && isActive
    if !shouldRun {
      flushTimer?.cancel()
      flushTimer = nil
      return
    }
    guard flushTimer == nil, let configuration else { return }
    let interval = configuration.options.effectiveFlushInterval
    let timer = DispatchSource.makeTimerSource(queue: queue)
    timer.schedule(deadline: .now() + interval, repeating: interval, leeway: .seconds(1))
    timer.setEventHandler { [weak self] in self?.requestFlush() }
    timer.resume()
    flushTimer = timer
  }
}
