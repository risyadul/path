import Foundation
import Testing

@testable import PathCore

struct GzipTests {
  @Test func crc32MatchesTheStandardCheckValue() {
    #expect(CRC32.checksum(Data("123456789".utf8)) == 0xCBF4_3926)
    #expect(CRC32.checksum(Data()) == 0)
  }

  @Test func writesAGzipMemberThatRoundTrips() throws {
    let json = Data(String(repeating: #"{"event":"Order Created","n":1},"#, count: 500).utf8)
    let compressed = try Gzip.compress(json)
    #expect(Array(compressed.prefix(4)) == [0x1F, 0x8B, 0x08, 0x00])
    #expect(compressed.count < json.count / 5)
    #expect(try Gunzip.decompress(compressed) == json)
  }

  @Test func compressesIncompressibleData() throws {
    var generator = SystemRandomNumberGenerator()
    let random = Data((0..<10_000).map { _ in UInt8.random(in: .min ... .max, using: &generator) })
    #expect(try Gunzip.decompress(Gzip.compress(random)) == random)
  }
}
