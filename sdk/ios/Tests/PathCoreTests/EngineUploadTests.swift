import Foundation
import Testing

@testable import PathCore

/// End-to-end delivery through a URLProtocol stub.
struct EngineUploadTests {
  @Test func uploadsAGzippedBatchWithTheWriteKey() async throws {
    let harness = EngineHarness()
    harness.setUp()
    for index in 0..<3 {
      harness.engine.submit(.track("Order Created", properties: ["n": "\(index)"]))
    }
    harness.enqueue(.accepted(3))

    #expect(await harness.engine.flushAndWait())

    let request = try #require(harness.batchRequests.first)
    #expect(harness.batchRequests.count == 1)
    #expect(request.method == "POST")
    #expect(request.url.absoluteString == "https://\(harness.host)/ingest/v1/batch")
    #expect(request.headers["Authorization"] == "Bearer test-write-key")
    #expect(request.headers["Content-Encoding"] == "gzip")
    #expect(request.headers["Content-Type"] == "application/json")
    let envelope = try #require(try harness.batches().first)
    #expect(envelope["schema_version"] as? Int == 1)
    #expect((envelope["events"] as? [Any])?.count == 3)
    #expect(harness.pendingCount() == 0)
  }

  @Test func sendsAtMostFiftyEventsPerBatch() async throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.enqueue(.accepted(50), .accepted(50), .accepted(20))
    for index in 0..<120 {
      harness.engine.submit(.track("E\(index)", properties: [:]))
    }

    #expect(await harness.engine.flushAndWait())

    let sizes = try harness.batches().map { ($0["events"] as? [Any])?.count ?? 0 }
    #expect(sizes == [50, 50, 20])
    #expect(harness.pendingCount() == 0)
  }

  @Test func keepsRowsAndBatchIDAcrossNetworkErrors() async throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    harness.engine.submit(.track("B", properties: [:]))
    harness.enqueue(.networkError, .accepted(2))

    #expect(await harness.engine.flushAndWait() == false)
    #expect(harness.pendingCount() == 2)
    #expect(harness.engine.inspect { $0.lastFailureWasNetwork && $0.lastRetryDelay == 1 })

    try await waitFor { harness.pendingCount() == 0 }
    let ids = try harness.batches().map { $0["batch_id"] as? String }
    #expect(ids.count == 2)
    #expect(ids[0] != nil && ids[0] == ids[1])
    #expect(harness.pendingCount() == 0)
  }

  @Test func deletesFinalResultsAndResendsRetriesUnderTheSameBatchID() async throws {
    let harness = EngineHarness()
    harness.setUp()
    for name in ["A", "B", "C"] {
      harness.engine.submit(.track(name, properties: [:]))
    }
    harness.enqueue(.results(["accepted", "retry", "drop"]), .accepted(1), .accepted(1))

    #expect(await harness.engine.flushAndWait() == false)
    let pending = try harness.pendingEvents()
    #expect(pending.map { $0["event"] as? String } == ["B"])
    // Events captured while the retry waits are not added to the retried batch.
    harness.engine.submit(.track("D", properties: [:]))

    try await waitFor { harness.pendingCount() == 0 }
    let batches = try harness.batches()
    #expect(batches.count == 3)
    // The collector deduplicates its inserts by batch ID, so a retry must reuse it.
    #expect(batches[0]["batch_id"] as? String == batches[1]["batch_id"] as? String)
    #expect(batches[1]["batch_id"] as? String != batches[2]["batch_id"] as? String)
    let names = batches.map { batch in
      (batch["events"] as? [[String: Any]])?.map { $0["event"] as? String } ?? []
    }
    #expect(names[1] == ["B"])
    #expect(names[2] == ["D"])
  }

  @Test func halvesTheBatchAfter413() async throws {
    let harness = EngineHarness()
    harness.setUp()
    for index in 0..<4 {
      harness.engine.submit(.track("E\(index)", properties: [:]))
    }
    harness.enqueue(
      .json(413, #"{"code":"batch_too_large","message":"too big"}"#), .accepted(2), .accepted(2))

    #expect(await harness.engine.flushAndWait())

    let batches = try harness.batches()
    #expect(batches.map { ($0["events"] as? [Any])?.count ?? 0 } == [4, 2, 2])
    let ids = Set(batches.compactMap { $0["batch_id"] as? String })
    #expect(ids.count == 3)
    #expect(harness.engine.inspect { $0.batchLimit } == Engine.maxBatchEvents)
  }

  @Test func dropsASingleEventStillRejectedAsTooLarge() async throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("Huge", properties: [:]))
    harness.enqueue(.json(413, "{}"))

    #expect(await harness.engine.flushAndWait())
    #expect(harness.pendingCount() == 0)
  }

  @Test func dropsBatchesRejectedWithOtherClientErrors() async throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    harness.enqueue(.json(400, #"{"code":"invalid_envelope","message":"bad"}"#))

    #expect(await harness.engine.flushAndWait())
    #expect(harness.pendingCount() == 0)
  }

  @Test func pausesUploadsButKeepsTheQueueOnConfigurationErrors() async throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    harness.enqueue(.json(401, #"{"code":"unauthorized","message":"bad key"}"#), .accepted(2))

    #expect(await harness.engine.flushAndWait() == false)
    #expect(harness.pendingCount() == 1)
    // Capture continues, but nothing more is sent for the rest of the process.
    harness.engine.submit(.track("B", properties: [:]))
    harness.engine.submit(.flush)
    #expect(await harness.engine.flushAndWait() == false)
    #expect(harness.pendingCount() == 2)
    #expect(harness.batchRequests.count == 1)
    #expect(harness.engine.inspect { $0.flushTimer == nil && $0.retryTimer == nil })

    // The next launch tries again, resuming the unanswered batch under its batch ID.
    let relaunch = EngineHarness(directory: harness.directory, host: harness.host)
    relaunch.enqueue(.accepted(1), .accepted(1))
    relaunch.setUp(optIn: false)
    #expect(await relaunch.engine.flushAndWait())
    let ids =
      try harness.batches().map { $0["batch_id"] as? String }
      + relaunch.batches().map { $0["batch_id"] as? String }
    #expect(ids.count == 3 && ids[0] == ids[1] && ids[1] != ids[2])
  }

  @Test func backsOffOn429HonouringRetryAfter() async throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    harness.enqueue(
      .json(429, #"{"code":"rate_limited","message":"slow"}"#, headers: ["Retry-After": "120"]))

    #expect(await harness.engine.flushAndWait() == false)
    #expect(harness.pendingCount() == 1)
    let (delay, waiting) = harness.engine.inspect { ($0.lastRetryDelay, $0.retryTimer != nil) }
    #expect(delay == 120)
    #expect(waiting)
    // A flush during backoff does not hammer the collector.
    #expect(await harness.engine.flushAndWait() == false)
    #expect(harness.batchRequests.count == 1)
  }

  @Test func retriesServerErrorsWithJitteredBackoff() async throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    harness.enqueue(.json(503, "{}"))

    #expect(await harness.engine.flushAndWait() == false)
    let (delay, attempt) = harness.engine.inspect { ($0.lastRetryDelay, $0.backoff.attempt) }
    #expect(delay == Backoff.ceiling(forAttempt: 0))
    #expect(attempt == 1)
    #expect(harness.pendingCount() == 1)
  }

  @Test func networkRegainedSkipsAnOfflineBackoff() async throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    harness.enqueue(.networkError, .accepted(1))
    #expect(await harness.engine.flushAndWait() == false)

    let (resumedNow, networkType) = harness.engine.inspect { engine in
      engine.networkChanged(type: "none", isSatisfied: false)
      engine.networkChanged(type: "wifi", isSatisfied: true)
      return (
        engine.retryTimer == nil && engine.isUploading && engine.backoff.attempt == 0,
        engine.builder.context.network.type
      )
    }
    #expect(resumedNow)
    #expect(networkType == "wifi")
    #expect(await harness.engine.flushAndWait())
  }

  @Test func networkRegainedKeepsAServerRequestedDelay() async throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.engine.submit(.track("A", properties: [:]))
    harness.enqueue(.json(429, "{}", headers: ["Retry-After": "60"]))
    #expect(await harness.engine.flushAndWait() == false)

    let isStillWaiting = harness.engine.inspect { engine in
      engine.networkChanged(type: "none", isSatisfied: false)
      engine.networkChanged(type: "cellular", isSatisfied: true)
      return engine.retryTimer != nil && !engine.isUploading
    }
    #expect(isStillWaiting)
  }

  @Test func flushesAutomaticallyAtFiftyQueuedEvents() async throws {
    let harness = EngineHarness()
    harness.setUp()
    harness.enqueue(.accepted(50))
    for index in 0..<50 {
      harness.engine.submit(.track("E\(index)", properties: [:]))
    }
    #expect(await harness.engine.flushAndWait())
    #expect(harness.batchRequests.count == 1)
  }
}
