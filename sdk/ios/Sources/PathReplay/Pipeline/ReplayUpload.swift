import Foundation
import PathCore

/// Builds `POST {endpoint}/v1/replay` requests and classifies their responses with the same
/// rules as event batches.
enum ReplayUpload {
  static let path = "v1/replay"

  enum Outcome: Equatable, Sendable {
    /// 2xx: the collector stored the chunk.
    case delivered
    /// 408, 429, 5xx or an unexpected status: keep the chunk and back off.
    case retryLater(retryAfter: TimeInterval?)
    case networkError
    /// 401, 403, 404 or 407: stop uploading for the rest of the process, keep the chunks.
    case misconfigured(status: Int)
    /// Any other 4xx, including 413: the chunk itself was refused, so it is dropped.
    case rejected(status: Int)
  }

  /// `body` is the gzipped protobuf as stored in the queue.
  static func request(endpoint: URL, writeKey: String, gzippedBody body: Data) -> URLRequest {
    var request = URLRequest(url: endpoint.appendingPathComponent(path))
    request.httpMethod = "POST"
    request.timeoutInterval = 30
    request.setValue("Bearer \(writeKey)", forHTTPHeaderField: "Authorization")
    request.setValue("application/x-protobuf", forHTTPHeaderField: "Content-Type")
    request.setValue("gzip", forHTTPHeaderField: "Content-Encoding")
    request.httpBody = body
    return request
  }

  static func classify(status: Int, retryAfterHeader: String?, now: Date) -> Outcome {
    switch status {
    case 200..<300:
      return .delivered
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
