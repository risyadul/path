import Foundation

@testable import PathCore

/// Test-only gzip reader that also verifies the CRC-32 and size trailer.
enum Gunzip {
  struct Failure: Error {}

  static func decompress(_ data: Data) throws -> Data {
    let bytes = [UInt8](data)
    guard bytes.count >= 18, bytes[0] == 0x1F, bytes[1] == 0x8B, bytes[2] == 0x08, bytes[3] == 0
    else { throw Failure() }
    let deflated = Data(bytes[10..<(bytes.count - 8)])
    let inflated = try (deflated as NSData).decompressed(using: .zlib) as Data
    let trailer = Array(bytes.suffix(8))
    let crc = littleEndian(trailer[0..<4])
    let size = littleEndian(trailer[4..<8])
    guard crc == CRC32.checksum(inflated), size == UInt32(truncatingIfNeeded: inflated.count) else {
      throw Failure()
    }
    return inflated
  }

  private static func littleEndian(_ bytes: ArraySlice<UInt8>) -> UInt32 {
    bytes.reversed().reduce(0) { ($0 << 8) | UInt32($1) }
  }
}
