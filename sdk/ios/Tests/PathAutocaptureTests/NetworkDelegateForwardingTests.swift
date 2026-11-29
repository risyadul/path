import Foundation
import Network
import PathCore
import Testing

@testable import PathAutocapture

/// Records which delegate callbacks reached the wrapped app delegate.
private class EventLog: NSObject, @unchecked Sendable {
  private let lock = NSLock()
  private var events: [String] = []

  var received: [String] { lock.withLock { events } }

  func record(_ event: String) {
    lock.withLock { events.append(event) }
  }

  func wait(for event: String) async {
    for _ in 0..<300 where !received.contains(event) {
      try? await Task.sleep(nanoseconds: 10_000_000)
    }
  }
}

private final class ChallengeSpy: EventLog, URLSessionTaskDelegate {
  func urlSession(
    _ session: URLSession, task: URLSessionTask, didReceive challenge: URLAuthenticationChallenge,
    completionHandler:
      @escaping @Sendable (URLSession.AuthChallengeDisposition, URLCredential?)
      -> Void
  ) {
    record("task-challenge")
    completionHandler(.cancelAuthenticationChallenge, nil)
  }

  func urlSession(
    _ session: URLSession, task: URLSessionTask, didCompleteWithError error: (any Error)?
  ) {
    record("complete")
  }
}

private final class SessionChallengeSpy: EventLog, URLSessionDelegate {
  func urlSession(
    _ session: URLSession, didReceive challenge: URLAuthenticationChallenge,
    completionHandler:
      @escaping @Sendable (URLSession.AuthChallengeDisposition, URLCredential?)
      -> Void
  ) {
    record("session-challenge")
    completionHandler(.cancelAuthenticationChallenge, nil)
  }
}

private final class WebSocketSpy: EventLog, URLSessionWebSocketDelegate {
  func urlSession(
    _ session: URLSession, webSocketTask: URLSessionWebSocketTask, didOpenWithProtocol: String?
  ) {
    record("open")
  }
}

private final class StreamSpy: EventLog, URLSessionStreamDelegate {
  func urlSession(
    _ session: URLSession, streamTask: URLSessionStreamTask, didBecome inputStream: InputStream,
    outputStream: OutputStream
  ) {
    inputStream.close()
    outputStream.close()
    record("streams")
  }
}

/// Asks for credentials on every request, then fails it once the client answers.
private final class ChallengeURLProtocol: URLProtocol, URLAuthenticationChallengeSender,
  @unchecked Sendable
{
  override class func canInit(with request: URLRequest) -> Bool { true }
  override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

  override func startLoading() {
    let space = URLProtectionSpace(
      host: request.url?.host ?? "example.com", port: 443, protocol: "https", realm: "test",
      authenticationMethod: NSURLAuthenticationMethodHTTPBasic)
    let challenge = URLAuthenticationChallenge(
      protectionSpace: space, proposedCredential: nil, previousFailureCount: 0,
      failureResponse: nil, error: nil, sender: self)
    client?.urlProtocol(self, didReceive: challenge)
  }

  override func stopLoading() {}

  private func finish() {
    client?.urlProtocol(self, didFailWithError: URLError(.userCancelledAuthentication))
  }

  func use(_ credential: URLCredential, for challenge: URLAuthenticationChallenge) { finish() }
  func continueWithoutCredential(for challenge: URLAuthenticationChallenge) { finish() }
  func cancel(_ challenge: URLAuthenticationChallenge) { finish() }
  func performDefaultHandling(for challenge: URLAuthenticationChallenge) { finish() }
  func rejectProtectionSpaceAndContinue(with challenge: URLAuthenticationChallenge) { finish() }
}

/// A listener on the loopback interface: a WebSocket server, or a TCP server that closes each
/// connection as soon as it opens.
private final class LoopbackServer: @unchecked Sendable {
  private let listener: NWListener
  private let queue = DispatchQueue(label: "path.tests.loopback")
  private var connections: [NWConnection] = []

  init(webSocket: Bool) throws {
    let parameters = NWParameters.tcp
    if webSocket {
      parameters.defaultProtocolStack.applicationProtocols.insert(
        NWProtocolWebSocket.Options(), at: 0)
    }
    parameters.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: .any)
    listener = try NWListener(using: parameters)
    listener.newConnectionHandler = { [weak self] connection in
      guard let self else { return }
      self.connections.append(connection)
      connection.stateUpdateHandler = { state in
        if !webSocket, case .ready = state { connection.cancel() }
      }
      connection.start(queue: self.queue)
    }
    listener.start(queue: queue)
  }

  func port() async throws -> UInt16 {
    for _ in 0..<300 {
      if let port = listener.port?.rawValue, port != 0 { return port }
      try await Task.sleep(nanoseconds: 10_000_000)
    }
    throw URLError(.cannotConnectToHost)
  }

  func stop() {
    listener.cancel()
    queue.sync { for connection in connections { connection.cancel() } }
  }
}

struct NetworkDelegateForwardingTests {
  private func session(
    wrapping delegate: any URLSessionDelegate, protocols: [AnyClass] = []
  ) -> URLSession {
    let configuration = URLSessionConfiguration.ephemeral
    configuration.protocolClasses = protocols
    let metrics = PathURLSessionMetrics(forwardingTo: delegate, submit: { _ in })
    return URLSession(configuration: configuration, delegate: metrics, delegateQueue: nil)
  }

  @Test func reportsTheWrappedDelegatesProtocols() {
    let metrics = PathURLSessionMetrics(forwardingTo: WebSocketSpy(), submit: { _ in })
    #expect(metrics.conforms(to: URLSessionWebSocketDelegate.self))
    #expect(metrics.conforms(to: URLSessionTaskDelegate.self))
    #expect(!metrics.conforms(to: URLSessionStreamDelegate.self))
    let streams = PathURLSessionMetrics(forwardingTo: StreamSpy(), submit: { _ in })
    #expect(streams.conforms(to: URLSessionStreamDelegate.self))
    let bare = PathURLSessionMetrics(forwardingTo: nil, submit: { _ in })
    #expect(!bare.conforms(to: URLSessionWebSocketDelegate.self))
  }

  @Test func forwardsTaskAuthenticationChallenges() async throws {
    let spy = ChallengeSpy()
    let session = session(wrapping: spy, protocols: [ChallengeURLProtocol.self])
    defer { session.invalidateAndCancel() }
    session.dataTask(with: try #require(URL(string: "https://api.example.com/private"))).resume()
    await spy.wait(for: "complete")
    #expect(spy.received == ["task-challenge", "complete"])
  }

  /// Session-level challenges (server trust) need TLS, which a loopback test server cannot
  /// offer, so the challenge is delivered the way `URLSession` does it: through its delegate.
  @Test func forwardsSessionAuthenticationChallenges() throws {
    let spy = SessionChallengeSpy()
    let session = session(wrapping: spy)
    defer { session.invalidateAndCancel() }
    let space = URLProtectionSpace(
      host: "api.example.com", port: 443, protocol: "https", realm: nil,
      authenticationMethod: NSURLAuthenticationMethodServerTrust)
    let sender = ChallengeURLProtocol(
      request: URLRequest(url: try #require(URL(string: "https://api.example.com"))),
      cachedResponse: nil, client: nil)
    let challenge = URLAuthenticationChallenge(
      protectionSpace: space, proposedCredential: nil, previousFailureCount: 0,
      failureResponse: nil, error: nil, sender: sender)
    let delegate = try #require(session.delegate)
    #expect(
      delegate.responds(
        to: #selector(URLSessionDelegate.urlSession(_:didReceive:completionHandler:))))
    delegate.urlSession?(session, didReceive: challenge) { _, _ in }
    #expect(spy.received == ["session-challenge"])
  }

  @Test func forwardsWebSocketOpen() async throws {
    let server = try LoopbackServer(webSocket: true)
    defer { server.stop() }
    let port = try await server.port()
    let spy = WebSocketSpy()
    let session = session(wrapping: spy)
    defer { session.invalidateAndCancel() }
    let task = session.webSocketTask(with: try #require(URL(string: "ws://127.0.0.1:\(port)/")))
    task.resume()
    await spy.wait(for: "open")
    #expect(spy.received == ["open"])
    task.cancel(with: .goingAway, reason: nil)
  }

  @Test func forwardsStreamTaskCallbacks() async throws {
    let server = try LoopbackServer(webSocket: false)
    defer { server.stop() }
    let port = try await server.port()
    let spy = StreamSpy()
    let session = session(wrapping: spy)
    defer { session.invalidateAndCancel() }
    let task = session.streamTask(withHostName: "127.0.0.1", port: Int(port))
    task.resume()
    task.captureStreams()
    await spy.wait(for: "streams")
    #expect(spy.received == ["streams"])
  }
}
