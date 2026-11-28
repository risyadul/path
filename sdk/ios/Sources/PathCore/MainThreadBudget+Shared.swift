extension MainThreadBudget {
  /// The one instance every Path module measures its main-thread work with, so all capture
  /// paths together stay within 2% of the trailing second.
  package static let shared = MainThreadBudget(maxRollingPercent: 2)
}
