import Foundation

/// Identity, consent, session and screen state persisted across launches.
package struct PathState: Codable, Equatable, Sendable {
  package var anonymousID: String
  package var deviceID: String
  package var userID: String?
  package var superProperties: [String: String]
  package var isOptedIn: Bool
  package var session: SessionTracker
  package var screen: ScreenState

  /// A fresh install starts opted out with new random identifiers.
  package static func fresh(at date: Date) -> PathState {
    PathState(
      anonymousID: UUIDv7.string(at: date),
      deviceID: UUID().uuidString.lowercased(),
      userID: nil,
      superProperties: [:],
      isOptedIn: false,
      session: SessionTracker(),
      screen: ScreenState()
    )
  }

  /// `reset()` replaces both identifiers and forgets the user, but keeps consent.
  package mutating func reset(at date: Date) {
    let isOptedIn = isOptedIn
    self = .fresh(at: date)
    self.isOptedIn = isOptedIn
  }
}
