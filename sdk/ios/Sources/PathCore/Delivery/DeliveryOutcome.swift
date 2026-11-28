import Foundation

package enum EventResult: Equatable, Sendable {
  case accepted
  case retry
  case drop

  /// Whether the row can leave the queue.
  package var isFinal: Bool { self != .retry }
}

/// What the queue should do after a batch request finishes.
package enum DeliveryOutcome: Equatable, Sendable {
  /// HTTP 200 with one result per event; missing or unknown results count as `retry`.
  case results([EventResult])
  /// 408, 429, 5xx, an unreadable 2xx or an unexpected status. Keep the rows and the batch ID.
  case retryLater(retryAfter: TimeInterval?)
  /// The request never got an HTTP response.
  case networkError
  /// HTTP 413. Split the batch.
  case tooLarge
  /// 401, 403, 404 or 407: a write key, endpoint or proxy problem that every batch would hit.
  /// Stop uploading for the rest of the process and keep the rows.
  case misconfigured(status: Int)
  /// Any other 4xx: the payload itself was refused. Drop the batch.
  case rejected(status: Int)

  package static func classify(
    status: Int,
    retryAfterHeader: String?,
    body: Data?,
    eventCount: Int,
    now: Date
  ) -> DeliveryOutcome {
    switch status {
    case 200..<300:
      guard let body, let results = BatchResponse.parse(body, eventCount: eventCount) else {
        return .retryLater(retryAfter: nil)
      }
      return .results(results)
    case 413:
      return .tooLarge
    case 408, 429, 500..<600:
      return .retryLater(retryAfter: Backoff.retryAfter(retryAfterHeader, now: now))
    case 401, 403, 404, 407:
      return .misconfigured(status: status)
    case 400..<500:
      return .rejected(status: status)
    default:
      return .retryLater(retryAfter: nil)
    }
  }
}

/// Tolerant reader for `batch-response.json`: unknown fields are ignored, results are matched by
/// index, and anything missing, duplicated, out of range or unrecognised stays queued.
package enum BatchResponse {
  package static func parse(_ data: Data, eventCount: Int) -> [EventResult]? {
    guard
      let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
      let entries = object["results"] as? [Any]
    else { return nil }

    var results = [EventResult](repeating: .retry, count: eventCount)
    var seen = Set<Int>()
    for case let entry as [String: Any] in entries {
      guard
        let number = entry["index"] as? NSNumber, !isBoolean(number),
        let index = Int(exactly: number.doubleValue), results.indices.contains(index),
        seen.insert(index).inserted
      else { continue }
      switch entry["status"] as? String {
      case "accepted": results[index] = .accepted
      case "drop": results[index] = .drop
      default: results[index] = .retry
      }
    }
    return results
  }

  private static func isBoolean(_ number: NSNumber) -> Bool {
    CFGetTypeID(number) == CFBooleanGetTypeID()
  }
}
