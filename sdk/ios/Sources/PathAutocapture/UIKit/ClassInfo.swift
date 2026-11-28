#if canImport(UIKit)
  import Foundation

  /// Per-class facts computed once and cached on the main thread, so taps and screens never
  /// pay for reflection or bundle lookups twice.
  @MainActor
  enum ClassInfo {
    struct Entry {
      /// Type name without module prefix or generic arguments.
      let name: String
      /// SwiftUI hosting views handle taps internally, so a tap there is never called dead.
      let isHostingView: Bool
    }

    private static var cache: [ObjectIdentifier: Entry] = [:]
    private static var systemCache: [ObjectIdentifier: Bool] = [:]
    private static let maxEntries = 2048

    static func entry(for type: AnyClass) -> Entry {
      let key = ObjectIdentifier(type)
      if let entry = cache[key] { return entry }
      let name = displayName(String(describing: type))
      let entry = Entry(name: name, isHostingView: name.contains("HostingView"))
      if cache.count >= maxEntries { cache.removeAll(keepingCapacity: true) }
      cache[key] = entry
      return entry
    }

    /// Whether the class is defined in an OS framework rather than in the app or its libraries.
    /// Only screens ask, so taps never pay for the bundle lookup.
    static func isSystem(_ type: AnyClass) -> Bool {
      let key = ObjectIdentifier(type)
      if let isSystem = systemCache[key] { return isSystem }
      let isSystem = Bundle(for: type).bundlePath.contains("/System/Library/")
      if systemCache.count >= maxEntries { systemCache.removeAll(keepingCapacity: true) }
      systemCache[key] = isSystem
      return isSystem
    }

    /// `Outer.Inner<Content>` → `Outer.Inner`.
    static func displayName(_ raw: String) -> String {
      let name = raw.firstIndex(of: "<").map { String(raw[..<$0]) } ?? raw
      return name.isEmpty ? "UIView" : name
    }
  }
#endif
