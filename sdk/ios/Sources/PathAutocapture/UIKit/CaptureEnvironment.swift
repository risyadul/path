#if canImport(UIKit)
  import PathCore

  /// What the main-thread observers depend on, replaceable in tests.
  @MainActor
  struct CaptureEnvironment {
    var submit: @Sendable (Command) -> Void
    var isTripped: @MainActor () -> Bool
    var trip: @MainActor (any Error) -> Void
    var budget: MainThreadBudget

    static var live: CaptureEnvironment {
      CaptureEnvironment(
        submit: { Engine.shared.submit($0) },
        isTripped: { PathKillSwitch.isTripped },
        trip: { PathKillSwitch.trip($0) },
        budget: .shared
      )
    }
  }

  enum AutocaptureError: Error {
    case missingMethod(String)
  }
#endif
