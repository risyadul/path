import Foundation

/// Turns a captured call into a wire event, advancing session and screen state.
package struct EventBuilder {
  package static let identifyEventName = "$identify"
  package static let aliasEventName = "$alias"

  package var context: EventContext
  package var timeZone: TimeZone = .current

  package init(context: EventContext) {
    self.context = context
  }

  package func track(
    _ name: String,
    properties: [String: String],
    at date: Date,
    state: inout PathState
  ) -> WireEvent? {
    let name = Truncation.string(name)
    guard !name.isEmpty else { return nil }
    return build(.track, name: name, properties: merged(properties, state), at: date, &state)
  }

  package func screen(
    _ name: String,
    properties: [String: String],
    at date: Date,
    state: inout PathState
  ) -> WireEvent? {
    let name = Truncation.string(name)
    guard !name.isEmpty else { return nil }
    touchSession(at: date, &state)
    state.screen.enter(name)
    return build(.screen, name: name, properties: merged(properties, state), at: date, &state)
  }

  /// Makes `name` the current screen without recording an event or touching the session, for
  /// `screen()` calls while nothing is recorded. Returns false for an empty name.
  package func enterScreen(_ name: String, state: inout PathState) -> Bool {
    let name = Truncation.string(name)
    guard !name.isEmpty else { return false }
    state.screen.enter(name)
    return true
  }

  /// Sets the user ID; returns the `$identify` event, or nil when the ID is empty or when it
  /// repeats the current user without traits. Identifying a different user than the current one
  /// first resets the identity (keeping consent), so the previous user's anonymous history is
  /// never linked to the new user.
  package func identify(
    _ userID: String,
    traits: [String: String],
    at date: Date,
    state: inout PathState
  ) -> WireEvent? {
    let userID = Truncation.string(userID)
    let traits = Truncation.properties(traits)
    guard !userID.isEmpty, userID != state.userID || !traits.isEmpty else { return nil }
    if let current = state.userID, current != userID {
      state.reset(at: date)
    }
    state.userID = userID
    return build(.identify, name: Self.identifyEventName, properties: traits, at: date, &state)
  }

  /// Links `previousID` (by default the user ID, else the anonymous ID) to `userID`. The
  /// identity is unchanged; the event alone carries `userID`. Returns nil for an empty or
  /// self-referencing link.
  package func alias(
    _ userID: String, previousID: String?, at date: Date, state: inout PathState
  ) -> WireEvent? {
    let userID = Truncation.string(userID)
    let previousID = Truncation.string(previousID ?? state.userID ?? state.anonymousID)
    guard !userID.isEmpty, !previousID.isEmpty, userID != previousID else { return nil }
    return build(
      .alias, name: Self.aliasEventName, properties: [:], alias: (userID, previousID), at: date,
      &state)
  }

  func merged(_ properties: [String: String], _ state: PathState) -> [String: String] {
    guard !state.superProperties.isEmpty else { return Truncation.properties(properties) }
    // Event properties win over super properties with the same name.
    let combined = state.superProperties.merging(properties) { _, event in event }
    return Truncation.properties(combined)
  }

  private func touchSession(at date: Date, _ state: inout PathState) {
    if state.session.touch(at: date).didRotate {
      state.screen.startSession()
    }
  }

  func build(
    _ kind: WireEvent.Kind,
    name: String,
    properties: [String: String],
    alias: (userID: String, previousID: String)? = nil,
    at date: Date,
    _ state: inout PathState
  ) -> WireEvent {
    touchSession(at: date, &state)
    var context = context
    context.device.id = state.deviceID
    return WireEvent(
      eventID: UUIDv7.string(at: date),
      event: name,
      type: kind,
      timestamp: Timestamp.string(from: date, timeZone: timeZone),
      anonymousID: state.anonymousID,
      userID: alias?.userID ?? state.userID,
      previousID: alias?.previousID,
      sessionID: state.session.id ?? UUIDv7.string(at: date),
      properties: properties,
      screen: WireEvent.Screen(
        name: state.screen.name,
        seq: state.screen.seq,
        previous: state.screen.previous
      ),
      context: context
    )
  }
}
