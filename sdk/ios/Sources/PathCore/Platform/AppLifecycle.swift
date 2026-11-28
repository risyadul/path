import Foundation

#if canImport(UIKit) && !os(watchOS)
  import UIKit
#endif

/// Forwards foreground and background transitions to the SDK queue. The handlers registered on
/// the main thread only post work to the queue, plus the background task assertion that keeps
/// the final flush alive.
package final class AppLifecycle {
  private var tokens: [NSObjectProtocol] = []

  /// `onBackground` receives a completion to call once the background flush has finished.
  /// `onProtectedDataAvailable` runs when the device is unlocked and protected files open.
  package init(
    onForeground: @escaping @Sendable () -> Void,
    onBackground: @escaping @Sendable (_ done: @escaping @Sendable () -> Void) -> Void,
    onProtectedDataAvailable: @escaping @Sendable () -> Void = {}
  ) {
    #if canImport(UIKit) && !os(watchOS)
      let center = NotificationCenter.default
      tokens.append(
        center.addObserver(
          forName: UIApplication.didBecomeActiveNotification, object: nil, queue: nil
        ) { _ in onForeground() })
      tokens.append(
        center.addObserver(
          forName: UIApplication.protectedDataDidBecomeAvailableNotification, object: nil,
          queue: nil
        ) { _ in onProtectedDataAvailable() })
      tokens.append(
        center.addObserver(
          forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: nil
        ) { _ in
          // UIKit posts this on the main thread.
          MainActor.assumeIsolated {
            let task = BackgroundTask.begin()
            onBackground { DispatchQueue.main.async { task.end() } }
          }
        })
    #endif
  }

  deinit {
    for token in tokens {
      NotificationCenter.default.removeObserver(token)
    }
  }
}

#if canImport(UIKit) && !os(watchOS)
  @MainActor
  private final class BackgroundTask {
    private var identifier = UIBackgroundTaskIdentifier.invalid

    static func begin() -> BackgroundTask {
      let task = BackgroundTask()
      task.identifier = UIApplication.shared.beginBackgroundTask(withName: "path.flush") {
        // The system is about to suspend the app; rows stay queued with their batch ID.
        MainActor.assumeIsolated { task.end() }
      }
      return task
    }

    nonisolated func end() {
      MainActor.assumeIsolated {
        guard identifier != .invalid else { return }
        UIApplication.shared.endBackgroundTask(identifier)
        identifier = .invalid
      }
    }
  }
#endif
