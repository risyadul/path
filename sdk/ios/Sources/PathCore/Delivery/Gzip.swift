import Foundation

package struct GzipError: Error {}

/// RFC 1952 gzip. `NSData.compressed(using: .zlib)` produces a raw DEFLATE stream (RFC 1951),
/// so this adds the gzip header and the CRC-32 and size trailer.
package enum Gzip {
  private static let header: [UInt8] = [
    0x1F, 0x8B,  // magic
    0x08,  // DEFLATE
    0x00,  // no flags
    0x00, 0x00, 0x00, 0x00,  // no modification time
    0x00,  // no extra flags
    0xFF,  // unknown OS
  ]

  package static func compress(_ data: Data) throws -> Data {
    guard let deflated = try? (data as NSData).compressed(using: .zlib) as Data else {
      throw GzipError()
    }
    var result = Data(capacity: header.count + deflated.count + 8)
    result.append(contentsOf: header)
    result.append(deflated)
    appendLittleEndian(CRC32.checksum(data), to: &result)
    appendLittleEndian(UInt32(truncatingIfNeeded: data.count), to: &result)
    return result
  }

  private static func appendLittleEndian(_ value: UInt32, to data: inout Data) {
    for shift in stride(from: 0, to: 32, by: 8) {
      data.append(UInt8(truncatingIfNeeded: value >> UInt32(shift)))
    }
  }
}

/// CRC-32 (IEEE 802.3, reflected polynomial 0xEDB88320) as gzip requires.
package enum CRC32 {
  private static let table: [UInt32] = (0..<256).map { index in
    var value = UInt32(index)
    for _ in 0..<8 {
      value = value & 1 == 1 ? 0xEDB8_8320 ^ (value >> 1) : value >> 1
    }
    return value
  }

  package static func checksum(_ data: Data) -> UInt32 {
    var crc: UInt32 = 0xFFFF_FFFF
    data.withUnsafeBytes { buffer in
      for byte in buffer {
        crc = table[Int((crc ^ UInt32(byte)) & 0xFF)] ^ (crc >> 8)
      }
    }
    return crc ^ 0xFFFF_FFFF
  }
}
