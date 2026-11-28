import Foundation

extension Engine {
  func setUp(_ request: SetupRequest, at date: Date) throws {
    guard configuration == nil else {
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

    let store = try StorageLocation.openStore(
      in: environment.storageDirectory(), limits: environment.limits)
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

    builder = EventBuilder(
      context: DeviceContext.make(
        screen: request.screen ?? .unknown, networkType: NetworkMonitor.unknownType))
    let expired = try store.purgeExpired(now: date)
    log.debug("Set up with \(store.count) queued events (\(expired) expired)")
    applyCachedConfig()
    startObservers()
    updateFlushTimer()
    if state.isOptedIn {
      fetchConfigIfNeeded(force: true)
      if store.count > 0 { requestFlush() }
    }
  }

  private func startObservers() {
    if environment.monitorsNetwork {
      networkMonitor = NetworkMonitor(queue: queue) { [weak self] type, isSatisfied in
        self?.networkChanged(type: type, isSatisfied: isSatisfied)
      }
    }
    if environment.observesLifecycle {
      lifecycle = AppLifecycle(
        onForeground: { [weak self] in self?.submit(.foreground) },
        onBackground: { [weak self] done in
          guard let self else { return done() }
          self.submit(.background(done: done))
        }
      )
    }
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
    let interval = max(1, configuration.options.flushInterval)
    let timer = DispatchSource.makeTimerSource(queue: queue)
    timer.schedule(deadline: .now() + interval, repeating: interval, leeway: .seconds(1))
    timer.setEventHandler { [weak self] in self?.requestFlush() }
    timer.resume()
    flushTimer = timer
  }
}
