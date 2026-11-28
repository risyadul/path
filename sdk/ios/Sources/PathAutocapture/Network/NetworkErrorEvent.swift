import Foundation
import PathCore

/// Decides whether a finished request becomes a `network_error` event and builds its payload.
enum NetworkErrorEvent {
  static let hostProperty = "$host"
  static let statusRange = 400...599
  static let maxMethodLength = 16
  static let maxDurationMilliseconds = 3_600_000.0

  /// Returns nil unless the response has an HTTP status from 400 to 599. Transport errors have
  /// no status, and the event schema requires one, so they are not recorded.
  static func make(
    method: String?, url: URL?, status: Int?, durationSeconds: Double
  ) -> (network: WireNetwork, properties: [String: String])? {
    guard let status, statusRange.contains(status), let url else { return nil }
    let method = method.flatMap { $0.isEmpty ? nil : $0 } ?? "GET"
    let network = WireNetwork(
      method: Truncation.string(method.uppercased(), maxLength: maxMethodLength),
      path: URLPathRedactor.path(of: url),
      status: status,
      durationMilliseconds: milliseconds(fromSeconds: durationSeconds)
    )
    var properties: [String: String] = [:]
    if let host = url.host, !host.isEmpty {
      properties[hostProperty] = Truncation.string(host.lowercased())
    }
    return (network, properties)
  }

  /// Finite, within the schema range, rounded to 0.01 ms.
  static func milliseconds(fromSeconds seconds: Double) -> Double {
    let milliseconds = seconds.isFinite ? seconds * 1000 : 0
    return (min(max(milliseconds, 0), maxDurationMilliseconds) * 100).rounded() / 100
  }
}
