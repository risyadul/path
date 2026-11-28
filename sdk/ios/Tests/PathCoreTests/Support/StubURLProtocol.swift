import Foundation

/// Serves canned responses for one host per test, so suites can run in parallel.
final class StubURLProtocol: URLProtocol, @unchecked Sendable {
  struct Reply: Sendable {
    var status: Int
    var headers: [String: String] = [:]
    var body = Data()
    /// Fail with a transport error instead of returning a response.
    var isNetworkError = false

    static func json(_ status: Int, _ body: String, headers: [String: String] = [:]) -> Reply {
      Reply(status: status, headers: headers, body: Data(body.utf8))
    }

    static let networkError = Reply(status: 0, isNetworkError: true)
  }

  struct Request: Sendable {
    var url: URL
    var method: String
    var headers: [String: String]
    var body: Data
  }

  typealias Handler = @Sendable (Request) -> Reply

  private static let lock = NSLock()
  nonisolated(unsafe) private static var handlers: [String: (token: UUID, handler: Handler)] = [:]

  /// Replaces any handler for `host`; returns a token for `unregister`.
  static func register(host: String, handler: @escaping Handler) -> UUID {
    let token = UUID()
    lock.withLock { handlers[host] = (token, handler) }
    return token
  }

  /// Removes the handler only if it is still the one `token` registered.
  static func unregister(host: String, token: UUID) {
    lock.withLock {
      if handlers[host]?.token == token { handlers[host] = nil }
    }
  }

  static func session() -> URLSession {
    let configuration = URLSessionConfiguration.ephemeral
    configuration.protocolClasses = [StubURLProtocol.self]
    return URLSession(configuration: configuration)
  }

  override class func canInit(with request: URLRequest) -> Bool { true }

  override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

  override func startLoading() {
    guard let url = request.url, let host = url.host,
      let handler = Self.lock.withLock({ Self.handlers[host]?.handler })
    else {
      client?.urlProtocol(self, didFailWithError: URLError(.cannotFindHost))
      return
    }
    let captured = Request(
      url: url,
      method: request.httpMethod ?? "GET",
      headers: request.allHTTPHeaderFields ?? [:],
      body: request.httpBody ?? Self.read(request.httpBodyStream)
    )
    let reply = handler(captured)
    if reply.isNetworkError {
      client?.urlProtocol(self, didFailWithError: URLError(.networkConnectionLost))
      return
    }
    let response = HTTPURLResponse(
      url: url, statusCode: reply.status, httpVersion: "HTTP/1.1", headerFields: reply.headers)
    if let response {
      client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
    }
    client?.urlProtocol(self, didLoad: reply.body)
    client?.urlProtocolDidFinishLoading(self)
  }

  override func stopLoading() {}

  private static func read(_ stream: InputStream?) -> Data {
    guard let stream else { return Data() }
    stream.open()
    defer { stream.close() }
    var data = Data()
    var buffer = [UInt8](repeating: 0, count: 16_384)
    while stream.hasBytesAvailable {
      let count = stream.read(&buffer, maxLength: buffer.count)
      guard count > 0 else { break }
      data.append(buffer, count: count)
    }
    return data
  }
}
