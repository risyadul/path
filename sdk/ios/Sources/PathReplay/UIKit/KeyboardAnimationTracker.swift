#if canImport(UIKit) && !os(watchOS)
  import QuartzCore
  import UIKit

  /// Whether the keyboard is moving: from a `keyboardWill…` notification until the matching
  /// `keyboardDid…` one, for at most `maxAnimationDuration` in case that never arrives.
  @MainActor
  final class KeyboardAnimationTracker {
    /// Longer than any keyboard animation (about 0.25–0.5 s).
    static let maxAnimationDuration: CFTimeInterval = 1

    private static let starts: [Notification.Name] = [
      UIResponder.keyboardWillShowNotification, UIResponder.keyboardWillHideNotification,
      UIResponder.keyboardWillChangeFrameNotification,
    ]
    private static let ends: [Notification.Name] = [
      UIResponder.keyboardDidShowNotification, UIResponder.keyboardDidHideNotification,
      UIResponder.keyboardDidChangeFrameNotification,
    ]

    /// Called when the keyboard stopped moving, so the screen can be captured again.
    var onSettled: () -> Void = {}
    private let now: () -> CFTimeInterval
    private var animatingSince: CFTimeInterval?
    private var observers: [NSObjectProtocol] = []

    init(now: @escaping () -> CFTimeInterval = { CACurrentMediaTime() }) {
      self.now = now
    }

    var isAnimating: Bool {
      guard let animatingSince else { return false }
      return now() - animatingSince < Self.maxAnimationDuration
    }

    func start(center: NotificationCenter) {
      guard observers.isEmpty else { return }
      for name in Self.starts {
        observers.append(
          center.addObserver(forName: name, object: nil, queue: nil) { [weak self] _ in
            MainActor.assumeIsolated { self?.animatingSince = self?.now() }
          })
      }
      for name in Self.ends {
        observers.append(
          center.addObserver(forName: name, object: nil, queue: nil) { [weak self] _ in
            MainActor.assumeIsolated {
              self?.animatingSince = nil
              self?.onSettled()
            }
          })
      }
    }
  }
#endif
