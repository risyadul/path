import Foundation
import PathCore

/// Records commands instead of handing them to the engine.
final class CommandRecorder: @unchecked Sendable {
  struct Autocapture {
    let properties: [String: String]
    let element: WireElement?
  }

  private let lock = NSLock()
  private var recorded: [Command] = []

  var submit: @Sendable (Command) -> Void {
    { [self] command in lock.withLock { recorded.append(command) } }
  }

  var commands: [Command] { lock.withLock { recorded } }

  /// Autocapture commands with their elements built, as the engine would build them.
  var autocaptures: [Autocapture] {
    commands.compactMap {
      guard case .autocapture(let properties, let element) = $0 else { return nil }
      return Autocapture(properties: properties, element: element())
    }
  }

  var screenNames: [String] {
    commands.compactMap {
      guard case .screen(let name, _) = $0 else { return nil }
      return name
    }
  }

  var networkErrors: [(network: WireNetwork, properties: [String: String])] {
    commands.compactMap {
      guard case .networkError(let network, let properties) = $0 else { return nil }
      return (network, properties)
    }
  }
}
