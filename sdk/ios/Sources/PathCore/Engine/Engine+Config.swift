import Foundation

extension Engine {
  private var configRequest: ConfigRequest? {
    guard let configuration else { return nil }
    return ConfigRequest(
      endpoint: configuration.endpoint,
      writeKey: configuration.writeKey,
      appVersion: builder.context.app.version,
      sdkName: DeviceContext.sdkName,
      sdkVersion: DeviceContext.sdkVersion
    )
  }

  /// Applies the cached response for the current cache key, so a kill switch holds from launch.
  func applyCachedConfig() {
    guard let request = configRequest, let cached = cachedConfig(for: request),
      let config = RemoteConfigParser.parse(cached.body)
    else { return }
    apply(config)
  }

  /// Fetches `/v1/config` at setup, on opt-in and at most hourly on foreground. Opted-out users
  /// cause no network traffic at all.
  func fetchConfigIfNeeded(force: Bool) {
    guard state.isOptedIn, !isTripped, !isFetchingConfig, let request = configRequest else {
      return
    }
    let now = environment.now()
    if !force, let lastConfigFetch,
      now.timeIntervalSince(lastConfigFetch) < Self.configRefreshInterval
    {
      return
    }
    let cached = cachedConfig(for: request)
    guard let urlRequest = request.make(etag: cached?.etag) else { return }
    isFetchingConfig = true
    lastConfigFetch = now
    urlSession.dataTask(with: urlRequest) { [weak self] data, response, _ in
      guard let self else { return }
      self.queue.async {
        self.finishConfigFetch(request, cached: cached, data: data, response: response)
      }
    }.resume()
  }

  private func finishConfigFetch(
    _ request: ConfigRequest, cached: CachedConfig?, data: Data?, response: URLResponse?
  ) {
    isFetchingConfig = false
    guard !isTripped, let store, let response = response as? HTTPURLResponse else { return }
    switch response.statusCode {
    case 200:
      guard let data, let config = RemoteConfigParser.parse(data) else { return }
      let entry = CachedConfig(etag: response.value(forHTTPHeaderField: "ETag"), body: data)
      do {
        try store.setValue(encoder.encode(entry), forKey: request.cacheKey)
      } catch {
        return trip(error)
      }
      apply(config)
    case 304:
      if let cached, let config = RemoteConfigParser.parse(cached.body) { apply(config) }
    default:
      log.debug("Config fetch returned HTTP \(response.statusCode); keeping the current config")
    }
  }

  private func cachedConfig(for request: ConfigRequest) -> CachedConfig? {
    guard let data = try? store?.value(forKey: request.cacheKey) else { return nil }
    return try? JSONDecoder().decode(CachedConfig.self, from: data)
  }

  private func apply(_ config: RemoteConfig) {
    remoteConfig = config
    let isDisabled = config.disablesSDK(appVersion: builder.context.app.version)
    guard isDisabled != isRemotelyDisabled else { return }
    isRemotelyDisabled = isDisabled
    log.debug(isDisabled ? "Disabled by remote config" : "Re-enabled by remote config")
    if isDisabled { cancelRetry() }
    updateFlushTimer()
    if !isDisabled { requestFlush() }
  }
}
