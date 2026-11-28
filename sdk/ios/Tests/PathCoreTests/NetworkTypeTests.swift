import Network
import Testing

@testable import PathCore

/// `context.network.type` uses the same values as Android.
struct NetworkTypeTests {
  private func type(satisfied: Bool = true, _ interfaces: NWInterface.InterfaceType...) -> String {
    NetworkMonitor.type(isSatisfied: satisfied) { interfaces.contains($0) }
  }

  @Test func mapsInterfacesToTheSharedValues() {
    #expect(type(.wifi) == "wifi")
    #expect(type(.cellular) == "cellular")
    #expect(type(.wiredEthernet) == "ethernet")
    #expect(type(.wifi, .cellular) == "wifi")
    // A VPN (utun) or loopback path without a physical interface.
    #expect(type(.other) == "other")
    #expect(type(.loopback) == "other")
    #expect(type() == "other")
    #expect(type(satisfied: false, .wifi) == "none")
    #expect(NetworkMonitor.unknownType == "unknown")
  }

  @Test func neverReportsAValueOutsideTheSharedSet() {
    let all: [NWInterface.InterfaceType] = [.wifi, .cellular, .wiredEthernet, .loopback, .other]
    for satisfied in [true, false] {
      for interface in all {
        #expect(NetworkMonitor.types.contains(type(satisfied: satisfied, interface)))
      }
    }
    #expect(
      NetworkMonitor.types == ["wifi", "cellular", "ethernet", "other", "none", "unknown"])
  }
}
