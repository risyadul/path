import Foundation
import Testing

@testable import PathCore

struct TimestampTests {
  private let date = Date(timeIntervalSince1970: 1_764_302_880.123)

  @Test func formatsUTCWithZ() {
    let utc = TimeZone(secondsFromGMT: 0)!
    #expect(Timestamp.string(from: date, timeZone: utc) == "2025-11-28T04:08:00.123Z")
  }

  @Test func formatsPositiveAndNegativeOffsets() {
    let jakarta = TimeZone(secondsFromGMT: 7 * 3600)!
    let newfoundland = TimeZone(secondsFromGMT: -(3 * 3600 + 1800))!
    #expect(Timestamp.string(from: date, timeZone: jakarta) == "2025-11-28T11:08:00.123+07:00")
    #expect(
      Timestamp.string(from: date, timeZone: newfoundland) == "2025-11-28T00:38:00.123-03:30")
  }

  @Test func handlesLeapDaysAndDatesBefore1970() {
    let utc = TimeZone(secondsFromGMT: 0)!
    let leapDay = Date(timeIntervalSince1970: 951_782_400)
    #expect(Timestamp.string(from: leapDay, timeZone: utc) == "2000-02-29T00:00:00.000Z")
    let before = Date(timeIntervalSince1970: -0.5)
    #expect(Timestamp.string(from: before, timeZone: utc) == "1969-12-31T23:59:59.500Z")
  }

  @Test func matchesTheSchemaPattern() {
    let pattern = #"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,9})?(Z|[+-]\d{2}:\d{2})"#
    for seconds in [-7 * 3600, 0, 5 * 3600 + 1800, 14 * 3600] {
      let value = Timestamp.string(from: Date(), timeZone: TimeZone(secondsFromGMT: seconds)!)
      #expect(fullyMatches(value, pattern), "\(value)")
    }
  }
}
