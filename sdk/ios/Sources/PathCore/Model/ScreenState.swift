/// The screen context every event carries: current name, sequence number and previous name.
package struct ScreenState: Codable, Equatable, Sendable {
  package private(set) var name = ""
  package private(set) var seq = 0
  package private(set) var previous: String?
  private var hasScreen = false

  package init() {}

  package mutating func enter(_ screenName: String) {
    if hasScreen {
      previous = name
      seq = min(seq + 1, 1_000_000_000)
    } else {
      previous = nil
      seq = 0
    }
    name = screenName
    hasScreen = true
  }

  /// A new session restarts the sequence but the user is still on the same screen.
  package mutating func startSession() {
    seq = 0
    previous = nil
  }
}
