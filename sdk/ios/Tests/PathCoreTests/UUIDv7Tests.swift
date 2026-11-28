import Foundation
import Testing

@testable import PathCore

struct UUIDv7Tests {
  private struct FixedGenerator: RandomNumberGenerator {
    var value: UInt64
    mutating func next() -> UInt64 { value }
  }

  @Test func encodesMillisecondTimestampVersionAndVariant() {
    var generator = FixedGenerator(value: .max)
    let date = Date(timeIntervalSince1970: 1_764_302_880.123)
    let uuid = UUIDv7.make(at: date, using: &generator)
    let bytes = withUnsafeBytes(of: uuid.uuid) { Array($0) }

    let milliseconds = bytes[0..<6].reduce(UInt64(0)) { ($0 << 8) | UInt64($1) }
    #expect(milliseconds == 1_764_302_880_123)
    #expect(bytes[6] >> 4 == 0x7)
    #expect(bytes[8] >> 6 == 0b10)
  }

  @Test func stringMatchesTheSchemaPatternInLowercase() {
    let value = UUIDv7.string(at: Date())
    let pattern = "[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}"
    #expect(fullyMatches(value, pattern))
  }

  @Test func sortsByCreationTimeAcrossMilliseconds() {
    let first = UUIDv7.string(at: Date(timeIntervalSince1970: 1_000))
    let second = UUIDv7.string(at: Date(timeIntervalSince1970: 1_000.002))
    #expect(first < second)
  }

  @Test func randomBitsDifferBetweenCalls() {
    let date = Date()
    #expect(UUIDv7.make(at: date) != UUIDv7.make(at: date))
  }
}
