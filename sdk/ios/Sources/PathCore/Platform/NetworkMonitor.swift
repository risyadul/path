import Foundation
import Network

/// Reports the current connection type and when connectivity returns, on the SDK queue.
package final class NetworkMonitor {
  package static let unknownType = "unknown"

  private let monitor = NWPathMonitor()

  /// `onChange(type, isSatisfied)` runs on `queue` for every path update.
  package init(queue: DispatchQueue, onChange: @escaping @Sendable (String, Bool) -> Void) {
    monitor.pathUpdateHandler = { path in
      onChange(Self.type(of: path), path.status == .satisfied)
    }
    monitor.start(queue: queue)
  }

  deinit {
    monitor.cancel()
  }

  private static func type(of path: NWPath) -> String {
    guard path.status == .satisfied else { return "none" }
    if path.usesInterfaceType(.wifi) { return "wifi" }
    if path.usesInterfaceType(.cellular) { return "cellular" }
    if path.usesInterfaceType(.wiredEthernet) { return "ethernet" }
    return "other"
  }
}
