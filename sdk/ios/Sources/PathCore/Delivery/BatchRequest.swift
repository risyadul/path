import Foundation

/// Builds `POST {endpoint}/v1/batch` requests.
package enum BatchRequest {
  package static let path = "v1/batch"

  /// The envelope is assembled around the stored event JSON so events are not re-encoded.
  package static func body(batchID: String, sentAt: String, payloads: [Data]) -> Data {
    var body = Data()
    body.reserveCapacity(payloads.reduce(128) { $0 + $1.count + 1 })
    body.append(contentsOf: #"{"schema_version":1,"sent_at":""#.utf8)
    body.append(contentsOf: sentAt.utf8)
    body.append(contentsOf: #"","batch_id":""#.utf8)
    body.append(contentsOf: batchID.utf8)
    body.append(contentsOf: #"","events":["#.utf8)
    for (index, payload) in payloads.enumerated() {
      if index > 0 { body.append(UInt8(ascii: ",")) }
      body.append(payload)
    }
    body.append(contentsOf: "]}".utf8)
    return body
  }

  package static func make(endpoint: URL, writeKey: String, body: Data) throws -> URLRequest {
    var request = URLRequest(url: endpoint.appendingPathComponent(path))
    request.httpMethod = "POST"
    request.timeoutInterval = 30
    request.setValue("Bearer \(writeKey)", forHTTPHeaderField: "Authorization")
    request.setValue("application/json", forHTTPHeaderField: "Content-Type")
    request.setValue("gzip", forHTTPHeaderField: "Content-Encoding")
    request.httpBody = try Gzip.compress(body)
    return request
  }
}
