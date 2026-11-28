import Foundation

extension Engine {
  /// Drains the queue batch by batch. `completion` gets true once the queue is empty, or false
  /// when delivery stopped early (backoff, opt-out, kill switch or uploads not allowed).
  func requestFlush(completion: (@Sendable (Bool) -> Void)? = nil) {
    if let completion { flushCompletions.append(completion) }
    guard canUpload, retryTimer == nil else {
      completeFlush(success: false)
      return
    }
    // An upload in flight finishes the drain and resolves the completions.
    guard !isUploading else { return }
    sendNextBatch()
  }

  func completeFlush(success: Bool) {
    if success { batchLimit = Self.maxBatchEvents }
    guard !flushCompletions.isEmpty else { return }
    let completions = flushCompletions
    flushCompletions = []
    for completion in completions {
      completion(success)
    }
  }

  func cancelRetry() {
    retryTimer?.cancel()
    retryTimer = nil
  }

  private func sendNextBatch() {
    guard canUpload, retryTimer == nil, let store, let configuration else {
      completeFlush(success: false)
      return
    }
    do {
      let now = environment.now()
      try store.purgeExpired(now: now)
      guard
        let batch = try store.nextBatch(
          maxEvents: batchLimit, maxBytes: Self.maxBatchBytes, makeID: { UUIDv7.string(at: now) })
      else {
        completeFlush(success: true)
        return
      }
      let body = BatchRequest.body(
        batchID: batch.id, sentAt: Timestamp.string(from: now), payloads: batch.payloads)
      let request = try BatchRequest.make(
        endpoint: configuration.endpoint, writeKey: configuration.writeKey, body: body)
      isUploading = true
      log.debug("Uploading \(batch.rowIDs.count) events")
      urlSession.dataTask(with: request) { [weak self] data, response, error in
        guard let self else { return }
        self.queue.async {
          self.finishUpload(batch, outcome: self.outcome(data, response, error, batch))
        }
      }.resume()
    } catch {
      trip(error)
    }
  }

  private func outcome(
    _ data: Data?, _ response: URLResponse?, _ error: (any Error)?,
    _ batch: PendingBatch
  ) -> DeliveryOutcome {
    guard error == nil, let response = response as? HTTPURLResponse else { return .networkError }
    return DeliveryOutcome.classify(
      status: response.statusCode,
      retryAfterHeader: response.value(forHTTPHeaderField: "Retry-After"),
      body: data,
      eventCount: batch.rowIDs.count,
      now: environment.now()
    )
  }

  private func finishUpload(_ batch: PendingBatch, outcome: DeliveryOutcome) {
    isUploading = false
    guard !isTripped, let store else {
      completeFlush(success: false)
      return
    }
    do {
      try apply(outcome, to: batch, store: store)
    } catch {
      trip(error)
    }
  }

  private func apply(_ outcome: DeliveryOutcome, to batch: PendingBatch, store: EventStore) throws {
    switch outcome {
    case .results(let results):
      let pairs = zip(batch.rowIDs, results)
      let finished = pairs.filter { $0.1.isFinal }.map(\.0)
      let remaining = pairs.filter { !$0.1.isFinal }.map(\.0)
      // Rows to retry keep their batch ID: the collector deduplicates its inserts by it, so a
      // resend after a partial write cannot store an event twice. `nextBatch` resumes them.
      try store.delete(rowIDs: finished)
      log.debug("Batch done: \(finished.count) final, \(remaining.count) to retry")
      lastFailureWasNetwork = false
      if remaining.isEmpty {
        backoff.reset()
        sendNextBatch()
      } else {
        scheduleRetry(retryAfter: nil)
      }
    case .retryLater(let retryAfter):
      log.debug("Batch deferred by the collector")
      lastFailureWasNetwork = false
      scheduleRetry(retryAfter: retryAfter)
    case .networkError:
      log.debug("Batch failed: network error")
      lastFailureWasNetwork = true
      scheduleRetry(retryAfter: nil)
    case .tooLarge:
      if batch.rowIDs.count <= 1 {
        log.debug("Dropped one event the collector rejected as too large")
        try store.delete(rowIDs: batch.rowIDs)
      } else {
        try store.release(rowIDs: batch.rowIDs)
        batchLimit = max(1, batch.rowIDs.count / 2)
        log.debug("Batch too large; retrying with at most \(batchLimit) events")
      }
      sendNextBatch()
    case .misconfigured(let status):
      // Queued rows keep their batch ID; the next launch retries and the age cap expires them.
      log.fault("Uploads paused for this process after HTTP \(status); check the write key")
      isUploadPaused = true
      updateFlushTimer()
      completeFlush(success: false)
    case .rejected(let status):
      log.debug("Dropped \(batch.rowIDs.count) events rejected with HTTP \(status)")
      try store.delete(rowIDs: batch.rowIDs)
      sendNextBatch()
    }
  }

  private func scheduleRetry(retryAfter: TimeInterval?) {
    let delay = backoff.nextDelay(retryAfter: retryAfter, jitter: environment.jitter)
    lastRetryDelay = delay
    log.debug("Next upload attempt in \(Int(delay.rounded(.up))) s")
    let timer = DispatchSource.makeTimerSource(queue: queue)
    timer.schedule(deadline: .now() + delay, leeway: .milliseconds(100))
    timer.setEventHandler { [weak self] in
      guard let self else { return }
      self.retryTimer = nil
      self.requestFlush()
    }
    cancelRetry()
    retryTimer = timer
    timer.resume()
    completeFlush(success: false)
  }
}
