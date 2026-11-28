import Foundation
import PathTestSupport
import Testing

@testable import PathCore

struct DeliveryOutcomeTests {
  private let now = Date(timeIntervalSince1970: 1_800_000_000)

  private func classify(
    _ status: Int, _ body: String? = nil, retryAfter: String? = nil, count: Int = 3
  )
    -> DeliveryOutcome
  {
    DeliveryOutcome.classify(
      status: status, retryAfterHeader: retryAfter, body: body.map { Data($0.utf8) },
      eventCount: count, now: now)
  }

  @Test func mapsPerEventResultsByIndex() {
    let body = """
      {"results":[{"index":2,"status":"drop","reason":"x"},{"index":0,"status":"accepted"},
      {"index":1,"status":"retry"}],"extra":true}
      """
    #expect(classify(200, body) == .results([.accepted, .retry, .drop]))
  }

  @Test func treatsMissingDuplicateUnknownAndOutOfRangeResultsAsRetry() {
    let body = """
      {"results":[{"index":0,"status":"accepted"},{"index":0,"status":"drop","reason":"x"},
      {"index":1,"status":"later"},{"index":7,"status":"accepted"},{"index":true,"status":"drop"},
      {"index":1.5,"status":"drop"},"junk"]}
      """
    #expect(classify(200, body) == .results([.accepted, .retry, .retry]))
  }

  @Test func retriesAnUnreadableSuccessBody() {
    #expect(classify(200, "not json") == .retryLater(retryAfter: nil))
    #expect(classify(200, #"{"ok":true}"#) == .retryLater(retryAfter: nil))
    #expect(classify(204) == .retryLater(retryAfter: nil))
  }

  @Test func retriesTransientStatusesAndHonoursRetryAfter() {
    #expect(classify(408) == .retryLater(retryAfter: nil))
    #expect(classify(429, retryAfter: "12") == .retryLater(retryAfter: 12))
    #expect(
      classify(503, retryAfter: "Thu, 15 Jan 2027 08:00:10 GMT") == .retryLater(retryAfter: 10))
    #expect(classify(500, retryAfter: "soon") == .retryLater(retryAfter: nil))
    #expect(classify(302) == .retryLater(retryAfter: nil))
  }

  @Test func splitsOn413AndDropsPayloadErrors() {
    #expect(classify(413) == .tooLarge)
    for status in [400, 410, 411, 415, 422, 451] {
      #expect(classify(status) == .rejected(status: status))
    }
  }

  @Test func treatsAuthAndRoutingErrorsAsMisconfiguration() {
    for status in [401, 403, 404, 407] {
      #expect(classify(status) == .misconfigured(status: status))
    }
  }

  @Test func readsTheSpecResponseFixtures() throws {
    for (name, data) in try SpecFiles.fixtures("valid") where name.hasPrefix("batch-response--") {
      let results = try #require(BatchResponse.parse(data, eventCount: 3), "\(name)")
      #expect(results.count == 3)
    }
    let mixed = try #require(
      try SpecFiles.fixtures("valid").first { $0.name == "batch-response--mixed-results" })
    #expect(BatchResponse.parse(mixed.data, eventCount: 3) == [.accepted, .drop, .accepted])
    for (_, data) in try SpecFiles.fixtures("invalid") {
      _ = BatchResponse.parse(data, eventCount: 2000)
    }
  }
}
