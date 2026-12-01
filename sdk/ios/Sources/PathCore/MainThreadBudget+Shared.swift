extension MainThreadBudget {
  /// The one instance every Path module measures its main-thread work with, so all capture
  /// paths together stay within 5% of the trailing second (50 ms).
  package static let shared = MainThreadBudget(maxRollingPercent: 5)
}
