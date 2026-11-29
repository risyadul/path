import Foundation
import PathCore

/// Records failed HTTP requests (status 400–599) as `network_error` events.
///
/// Opt-in: attach it as a session delegate, wrapping your own delegate if you have one,
/// or pass it as a task delegate on iOS 15 and later. Path never swizzles `URLSession` and
/// never registers a `URLProtocol`.
///
/// ```swift
/// let session = URLSession(
///   configuration: .default,
///   delegate: PathURLSessionMetrics(forwardingTo: myDelegate),
///   delegateQueue: nil)
/// // or, per task:
/// let (data, response) = try await URLSession.shared.data(
///   for: request, delegate: PathURLSessionMetrics.shared)
/// ```
///
/// Events carry the method, the path without query or fragment with ID-like segments
/// replaced by `:id`, the status, the duration from the task metrics and the host. Headers and
/// bodies are never read. Delegate methods you implement in the wrapped delegate are still
/// called, including the metrics callback this class also handles.
public final class PathURLSessionMetrics: NSObject, URLSessionTaskDelegate, @unchecked Sendable {
  /// A shared instance without a wrapped delegate, for use as a task delegate.
  public static let shared = PathURLSessionMetrics()

  private let wrapped: (any URLSessionDelegate)?
  private let submit: @Sendable (Command) -> Void

  /// - Parameter delegate: Your session delegate. Every callback is forwarded to it.
  public convenience init(forwardingTo delegate: (any URLSessionDelegate)? = nil) {
    self.init(forwardingTo: delegate, submit: { Engine.shared.submit($0) })
  }

  init(
    forwardingTo delegate: (any URLSessionDelegate)?,
    submit: @escaping @Sendable (Command) -> Void
  ) {
    wrapped = delegate
    self.submit = submit
    super.init()
  }

  // MARK: Forwarding

  public override func responds(to selector: Selector!) -> Bool {
    super.responds(to: selector) || (wrapped?.responds(to: selector) ?? false)
  }

  /// `URLSession` asks whether its delegate adopts the data, stream and WebSocket delegate
  /// protocols before it delivers some of their callbacks, so the wrapped delegate's protocols
  /// count as this object's.
  public override func conforms(to aProtocol: Protocol) -> Bool {
    super.conforms(to: aProtocol) || (wrapped?.conforms(to: aProtocol) ?? false)
  }

  public override func forwardingTarget(for selector: Selector!) -> Any? {
    if let wrapped, wrapped.responds(to: selector) { return wrapped }
    return super.forwardingTarget(for: selector)
  }

  // MARK: URLSessionTaskDelegate

  /// The metrics include the final response, so the event is built here alone; completion is
  /// only forwarded.
  public func urlSession(
    _ session: URLSession, task: URLSessionTask, didFinishCollecting metrics: URLSessionTaskMetrics
  ) {
    let response = metrics.transactionMetrics.last?.response ?? task.response
    let request = task.originalRequest ?? metrics.transactionMetrics.first?.request
    if let event = NetworkErrorEvent.make(
      method: request?.httpMethod,
      url: request?.url,
      status: (response as? HTTPURLResponse)?.statusCode,
      durationSeconds: metrics.taskInterval.duration
    ) {
      submit(.networkError(event.network, properties: event.properties))
    }
    (wrapped as? any URLSessionTaskDelegate)?.urlSession?(
      session, task: task, didFinishCollecting: metrics)
  }
}
