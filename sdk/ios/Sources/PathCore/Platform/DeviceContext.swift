import Foundation

#if canImport(UIKit)
  import UIKit
#endif

/// Screen size in points (portrait orientation) and scale.
package struct ScreenMetrics: Equatable, Sendable {
  package var width: Double
  package var height: Double
  package var density: Double

  /// Used until the main thread has reported the real metrics; density must be positive.
  package static let unknown = ScreenMetrics(width: 0, height: 0, density: 1)

  /// Reads UIKit on the main actor. This is the only context value that needs the main thread.
  @MainActor
  package static func current() -> ScreenMetrics {
    #if canImport(UIKit) && !os(watchOS)
      let screen = UIScreen.main
      let bounds = screen.fixedCoordinateSpace.bounds
      return ScreenMetrics(
        width: Double(bounds.width), height: Double(bounds.height), density: Double(screen.scale))
    #else
      return .unknown
    #endif
  }
}

/// Static device, app and OS context, gathered off the main thread.
package enum DeviceContext {
  package static let sdkName = "path-ios"
  package static let sdkVersion = "0.1.0"

  package static func make(bundle: Bundle = .main, screen: ScreenMetrics, networkType: String)
    -> EventContext
  {
    let info = bundle.infoDictionary ?? [:]
    let version = ProcessInfo.processInfo.operatingSystemVersion
    return EventContext(
      app: .init(
        id: Truncation.string(bundle.bundleIdentifier ?? ""),
        version: Truncation.string(info["CFBundleShortVersionString"] as? String ?? ""),
        build: Truncation.string(info["CFBundleVersion"] as? String ?? "")
      ),
      device: .init(model: Truncation.string(modelIdentifier()), manufacturer: "Apple", id: ""),
      os: .init(
        name: osName,
        version: "\(version.majorVersion).\(version.minorVersion).\(version.patchVersion)"
      ),
      screen: .init(width: screen.width, height: screen.height, density: screen.density),
      network: .init(type: networkType, carrier: ""),
      locale: Truncation.string(localeIdentifier()),
      sdk: .init(name: sdkName, version: sdkVersion)
    )
  }

  /// BCP 47 style tag such as `id-ID`, without calendar or numbering keywords.
  package static func localeIdentifier(_ locale: Locale = .current) -> String {
    let identifier = locale.identifier.split(separator: "@").first.map(String.init) ?? ""
    return identifier.replacingOccurrences(of: "_", with: "-")
  }

  private static var osName: String {
    #if os(iOS)
      return "iOS"
    #elseif os(macOS)
      return "macOS"
    #else
      return "unknown"
    #endif
  }

  /// Hardware model such as `iPhone16,2` (never a device identifier).
  private static func modelIdentifier() -> String {
    if let simulated = ProcessInfo.processInfo.environment["SIMULATOR_MODEL_IDENTIFIER"] {
      return simulated
    }
    var system = utsname()
    guard uname(&system) == 0 else { return "" }
    let bytes = withUnsafeBytes(of: system.machine) { buffer in
      buffer.prefix { $0 != 0 }
    }
    return String(decoding: bytes, as: UTF8.self)
  }
}
