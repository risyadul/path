import Foundation

/// A public API call captured on the caller's thread and replayed on the SDK queue.
package enum Command: Sendable {
  case setup(SetupRequest)
  case screenMetrics(ScreenMetrics)
  case track(String, properties: [String: String])
  case screen(String, properties: [String: String])
  /// From `PathAutocapture`: `element` turns an immutable main-thread capture into the wire
  /// element on the SDK queue, so selector building and encoding never run on the main thread.
  /// It returns nil to drop the event.
  case autocapture(properties: [String: String], element: @Sendable () -> WireElement?)
  case networkError(WireNetwork, properties: [String: String])
  case identify(String, traits: [String: String])
  case alias(String, previousID: String?)
  case reset
  case register([String: String])
  case unregister(String)
  case optIn
  case optOut
  case flush
  case foreground
  /// The device was unlocked, so files protected until first unlock can be opened.
  case protectedDataAvailable
  case background(done: @Sendable () -> Void)

  /// Which cap a call counts against while it waits for the SDK queue. Calls over their cap are
  /// dropped. Setup, consent, `reset` and background calls always run, so privacy choices take
  /// effect and background tasks end.
  var admission: Admission {
    switch self {
    case .track, .screen, .autocapture, .networkError: return .event
    case .setup, .optIn, .optOut, .reset, .background: return .always
    case .screenMetrics, .identify, .alias, .register, .unregister, .flush, .foreground,
      .protectedDataAvailable:
      return .control
    }
  }

  enum Admission {
    case event
    case control
    case always
  }
}

package struct SetupRequest: Sendable {
  package var writeKey: String
  package var endpoint: URL
  package var options: PathOptions
  /// Captured on the main thread by `Path.setup` when it is called there.
  package var screen: ScreenMetrics?

  package init(writeKey: String, endpoint: URL, options: PathOptions, screen: ScreenMetrics?) {
    self.writeKey = writeKey
    self.endpoint = endpoint
    self.options = options
    self.screen = screen
  }
}

/// Dependencies the engine reads, replaceable in tests.
package struct EngineEnvironment: Sendable {
  package var storageDirectory: @Sendable () throws -> URL
  package var makeURLSession: @Sendable () -> URLSession
  package var now: @Sendable () -> Date
  /// Picks a backoff delay within the given range.
  package var jitter: @Sendable (ClosedRange<TimeInterval>) -> TimeInterval
  package var limits: QueueLimits
  package var observesLifecycle: Bool
  package var monitorsNetwork: Bool
  /// Whether a tripped engine also sets the main-actor `PathKillSwitch` other modules read.
  package var updatesProcessKillSwitch: Bool

  package init(
    storageDirectory: @escaping @Sendable () throws -> URL,
    makeURLSession: @escaping @Sendable () -> URLSession,
    now: @escaping @Sendable () -> Date = { Date() },
    jitter: @escaping @Sendable (ClosedRange<TimeInterval>) -> TimeInterval = {
      Double.random(in: $0)
    },
    limits: QueueLimits = QueueLimits(),
    observesLifecycle: Bool,
    monitorsNetwork: Bool,
    updatesProcessKillSwitch: Bool
  ) {
    self.storageDirectory = storageDirectory
    self.makeURLSession = makeURLSession
    self.now = now
    self.jitter = jitter
    self.limits = limits
    self.observesLifecycle = observesLifecycle
    self.monitorsNetwork = monitorsNetwork
    self.updatesProcessKillSwitch = updatesProcessKillSwitch
  }

  package static let live = EngineEnvironment(
    storageDirectory: { try StorageLocation.defaultDirectory() },
    makeURLSession: {
      let configuration = URLSessionConfiguration.ephemeral
      configuration.httpCookieStorage = nil
      configuration.urlCache = nil
      configuration.requestCachePolicy = .reloadIgnoringLocalCacheData
      configuration.httpMaximumConnectionsPerHost = 1
      configuration.httpShouldSetCookies = false
      configuration.urlCredentialStorage = nil
      // A stalled upload gives up and retries with backoff instead of holding the batch.
      configuration.timeoutIntervalForResource = 60
      return URLSession(configuration: configuration)
    },
    observesLifecycle: true,
    monitorsNetwork: true,
    updatesProcessKillSwitch: true
  )
}

/// Process-wide kill switch, readable without locks from main-thread capture code in every Path
/// module. The SDK queue sets it after an internal error; it stays set until the process exits.
@MainActor
package enum PathKillSwitch {
  package internal(set) static var isTripped = false

  /// For internal errors in other Path modules: disables capture in every module and stops the
  /// shared engine for the rest of the process.
  package static func trip(_ error: any Error) {
    guard !isTripped else { return }
    isTripped = true
    Engine.shared.tripAsync(error)
  }
}
