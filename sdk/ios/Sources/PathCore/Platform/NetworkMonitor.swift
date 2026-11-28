import Foundation
import Network

/// Reports the current connection type and when connectivity returns, on the SDK queue.
package final class NetworkMonitor {
  package static let unknownType = "unknown"
  /// Every `context.network.type` value, shared with the Android SDK. VPN and loopback paths
  /// without a physical interface are `other`.
  package static let types = ["wifi", "cellular", "ethernet", "other", "none", unknownType]

  private let monitor = NWPathMonitor()

  /// `onChange(type, isSatisfied)` runs on `queue` for every path update.
  package init(queue: DispatchQueue, onChange: @escaping @Sendable (String, Bool) -> Void) {
    monitor.pathUpdateHandler = { path in
      let isSatisfied = path.status == .satisfied
      onChange(Self.type(isSatisfied: isSatisfied, uses: path.usesInterfaceType), isSatisfied)
    }
    monitor.start(queue: queue)
  }

  deinit {
    monitor.cancel()
  }

  static func type(isSatisfied: Bool, uses: (NWInterface.InterfaceType) -> Bool) -> String {
    guard isSatisfied else { return "none" }
    if uses(.wifi) { return "wifi" }
    if uses(.cellular) { return "cellular" }
    if uses(.wiredEthernet) { return "ethernet" }
    return "other"
  }
}
