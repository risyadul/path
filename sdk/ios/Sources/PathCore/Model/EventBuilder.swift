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

  /// Sets the user ID; returns the `$identify` event, or nil when the ID is empty. Identifying
  /// a different user than the current one first resets the identity (keeping consent), so the
  /// previous user's anonymous history is never linked to the new user.
  package func identify(
    _ userID: String,
    traits: [String: String],
    at date: Date,
    state: inout PathState
  ) -> WireEvent? {
    let userID = Truncation.string(userID)
    guard !userID.isEmpty else { return nil }
    if let current = state.userID, current != userID {
      state.reset(at: date)
    }
    state.userID = userID
    let traits = Truncation.properties(traits)
    return build(.identify, name: Self.identifyEventName, properties: traits, at: date, &state)
  }

  /// Links the current identity (user ID, else anonymous ID) to `userID` and adopts it.
  package func alias(_ userID: String, at date: Date, state: inout PathState) -> WireEvent? {
    let userID = Truncation.string(userID)
    let previousID = Truncation.string(state.userID ?? state.anonymousID)
    guard !userID.isEmpty, !previousID.isEmpty, userID != previousID else { return nil }
    state.userID = userID
    return build(
      .alias, name: Self.aliasEventName, properties: [:], previousID: previousID, at: date, &state)
  }

  private func merged(_ properties: [String: String], _ state: PathState) -> [String: String] {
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

  private func build(
    _ kind: WireEvent.Kind,
    name: String,
    properties: [String: String],
    previousID: String? = nil,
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
      userID: state.userID,
      previousID: previousID,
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
