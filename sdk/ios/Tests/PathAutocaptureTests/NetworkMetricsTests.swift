import Foundation
import PathCore
import Testing

@testable import PathAutocapture

/// Counts the callbacks the wrapped app delegate receives.
private final class AppDelegateSpy: NSObject, URLSessionDataDelegate, @unchecked Sendable {
  private let lock = NSLock()
  private var events: [String] = []

  var received: [String] { lock.withLock { events } }

  func urlSession(
    _ session: URLSession, task: URLSessionTask, didFinishCollecting metrics: URLSessionTaskMetrics
  ) {
    lock.withLock { events.append("metrics") }
  }

  func urlSession(
    _ session: URLSession, task: URLSessionTask, didCompleteWithError error: (any Error)?
  ) {
    lock.withLock { events.append("complete") }
  }

  func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
    lock.withLock { events.append("data") }
  }
}

struct NetworkMetricsTests {
  /// Runs one data task (without a completion handler, so every delegate callback fires) and
  /// waits until the wrapped delegate has seen it complete.
  private func run(
    _ urlString: String, method: String = "GET", spy: AppDelegateSpy = AppDelegateSpy()
  ) async throws -> CommandRecorder {
    let recorder = CommandRecorder()
    let delegate = PathURLSessionMetrics(forwardingTo: spy, submit: recorder.submit)
    let session = URLSession(
      configuration: StatusURLProtocol.configuration(), delegate: delegate, delegateQueue: nil)
    defer { session.finishTasksAndInvalidate() }
    var request = URLRequest(url: try #require(URL(string: urlString)))
    request.httpMethod = method
    session.dataTask(with: request).resume()
    for _ in 0..<200 where !spy.received.contains("complete") {
      try await Task.sleep(nanoseconds: 10_000_000)
    }
    #expect(spy.received.contains("complete"))
    return recorder
  }

  @Test func recordsHTTPErrorsWithARedactedPath() async throws {
    let recorder = try await run(
      "https://api.example.com/v1/orders/98765/items?status=503&token=secret", method: "post")

    let event = try #require(recorder.networkErrors.first)
    #expect(recorder.networkErrors.count == 1)
    #expect(event.network.method == "POST")
    #expect(event.network.path == "/v1/orders/:id/items")
    #expect(event.network.status == 503)
    #expect(event.network.durationMilliseconds >= 0)
    #expect(event.properties == ["$host": "api.example.com"])
  }

  @Test func ignoresSuccessesAndTransportErrors() async throws {
    #expect(try await run("https://api.example.com/ok?status=204").commands.isEmpty)
    #expect(try await run("https://api.example.com/redirect?status=302").commands.isEmpty)
    #expect(try await run("https://api.example.com/offline").commands.isEmpty)
  }

  @Test func forwardsEveryCallbackToTheWrappedDelegate() async throws {
    let spy = AppDelegateSpy()
    let recorder = try await run("https://api.example.com/missing?status=404", spy: spy)

    #expect(recorder.networkErrors.map(\.network.status) == [404])
    #expect(Set(spy.received) == ["metrics", "complete", "data"])
  }

  @Test func clampsTheMethodAndDuration() throws {
    let url = try #require(URL(string: "https://example.com/a"))
    let event = try #require(
      NetworkErrorEvent.make(
        method: String(repeating: "X", count: 40), url: url, status: 599,
        durationSeconds: 1e9))
    #expect(event.network.method.count == 16)
    #expect(event.network.durationMilliseconds == 3_600_000)
    #expect(NetworkErrorEvent.make(method: nil, url: url, status: 600, durationSeconds: 0) == nil)
    let defaulted = NetworkErrorEvent.make(
      method: "", url: url, status: 400, durationSeconds: .nan)
    #expect(defaulted?.network.method == "GET")
    #expect(defaulted?.network.durationMilliseconds == 0)
  }
}
