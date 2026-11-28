import Foundation

/// Path analytics.
///
/// Every call returns immediately: it records the time and a copy of its arguments and hands
/// them to a background queue. Users start opted out: until `optIn()`, no event is queued or
/// sent and no network request is made. Identity and super properties set meanwhile (`identify`,
/// `register`, `reset`) are still saved on the device for events after opt-in.
///
/// If your file also imports SwiftUI, refer to this type as `PathCore.Path`.
public enum Path {
  /// Configures the SDK. Call once, early, preferably on the main thread. Later calls are ignored.
  public static func setup(writeKey: String, endpoint: URL, options: PathOptions = PathOptions()) {
    let engine = Engine.shared
    let screen: ScreenMetrics? =
      Thread.isMainThread ? MainActor.assumeIsolated { ScreenMetrics.current() } : nil
    engine.submit(
      .setup(SetupRequest(writeKey: writeKey, endpoint: endpoint, options: options, screen: screen))
    )
    if screen == nil {
      DispatchQueue.main.async {
        let metrics = MainActor.assumeIsolated { ScreenMetrics.current() }
        engine.submit(.screenMetrics(metrics))
      }
    }
  }

  /// Records a custom event. Names and values longer than 255 characters are truncated.
  public static func track(_ event: String, properties: [String: String] = [:]) {
    Engine.shared.submit(.track(event, properties: properties))
  }

  /// Records a screen view and makes `name` the screen context of later events. While opted
  /// out or disabled by remote config, only the screen context is updated.
  public static func screen(_ name: String, properties: [String: String] = [:]) {
    Engine.shared.submit(.screen(name, properties: properties))
  }

  /// Sets the user ID carried by later events and records an `$identify` event with `traits`.
  /// Repeating the current user ID without traits records nothing.
  /// Identifying a different user than the current one first acts like `reset()`: new
  /// anonymous and device IDs, no super properties, new session; consent is kept.
  public static func identify(_ userID: String, traits: [String: String] = [:]) {
    Engine.shared.submit(.identify(userID, traits: traits))
  }

  /// Records an `$alias` event linking `previousId` to `userID`. `previousId` defaults to the
  /// current user ID, or the anonymous ID before `identify`. The current identity is unchanged:
  /// call `identify` to adopt `userID`.
  public static func alias(_ userID: String, previousId: String? = nil) {
    Engine.shared.submit(.alias(userID, previousID: previousId))
  }

  /// Forgets the user: new anonymous and device IDs, no user ID, no super properties, new
  /// session. Consent and already queued events are kept.
  public static func reset() {
    Engine.shared.submit(.reset)
  }

  /// Adds super properties sent with every later `track`, `screen` and autocaptured event.
  /// Event properties with the same name take precedence, and when an event would exceed 254
  /// properties, super properties are left out first.
  public static func register(_ properties: [String: String]) {
    Engine.shared.submit(.register(properties))
  }

  /// Removes one super property.
  public static func unregister(_ name: String) {
    Engine.shared.submit(.unregister(name))
  }

  /// Starts collecting and sending events. Users are opted out until this is called.
  public static func optIn() {
    Engine.shared.submit(.optIn)
  }

  /// Stops collecting and deletes every event not yet sent.
  public static func optOut() {
    Engine.shared.submit(.optOut)
  }

  /// Uploads queued events now instead of waiting for the next periodic flush.
  public static func flush() {
    Engine.shared.submit(.flush)
  }
}
