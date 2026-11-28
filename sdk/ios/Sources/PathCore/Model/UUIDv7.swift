import Foundation

/// RFC 9562 version 7 UUIDs: a 48-bit Unix millisecond timestamp followed by random bits.
package enum UUIDv7 {
  /// Takes its random bits from a version 4 `UUID()`, which uses the system CSPRNG.
  package static func make(at date: Date) -> UUID {
    stamped(UUID().uuid, at: date)
  }

  package static func make<Generator: RandomNumberGenerator>(
    at date: Date,
    using generator: inout Generator
  ) -> UUID {
    let random = (generator.next() as UInt64, generator.next() as UInt64)
    var uuid: uuid_t = (0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
    withUnsafeMutableBytes(of: &uuid) { bytes in
      withUnsafeBytes(of: random) { bytes.copyMemory(from: $0) }
    }
    return stamped(uuid, at: date)
  }

  /// Lowercase canonical form, as sent on the wire.
  package static func string(at date: Date) -> String {
    make(at: date).uuidString.lowercased()
  }

  /// Writes the timestamp, version and variant over `random`.
  private static func stamped(_ random: uuid_t, at date: Date) -> UUID {
    let milliseconds =
      UInt64(max(0, (date.timeIntervalSince1970 * 1000).rounded(.down))) & 0xFFFF_FFFF_FFFF
    var uuid = random
    withUnsafeMutableBytes(of: &uuid) { bytes in
      for index in 0..<6 {
        bytes[index] = UInt8(truncatingIfNeeded: milliseconds >> UInt64(8 * (5 - index)))
      }
      bytes[6] = 0x70 | (bytes[6] & 0x0F)
      bytes[8] = 0x80 | (bytes[8] & 0x3F)
    }
    return UUID(uuid: uuid)
  }
}
