import Foundation

/// Formats wire timestamps as `yyyy-MM-ddTHH:mm:ss.SSS` plus `Z` or a `±HH:mm` offset.
///
/// Hand-written instead of `ISO8601DateFormatter` so it is allocation-light, thread-safe and
/// independent of the user's locale and calendar settings.
package enum Timestamp {
  private static let millisecondsPerDay: Int64 = 86_400_000

  package static func string(from date: Date, timeZone: TimeZone = .current) -> String {
    let utcMilliseconds = Int64((date.timeIntervalSince1970 * 1000).rounded(.down))
    let offsetMinutes = timeZone.secondsFromGMT(for: date) / 60
    let localMilliseconds = utcMilliseconds + Int64(offsetMinutes) * 60_000
    let days = floorDivide(localMilliseconds, millisecondsPerDay)
    let millisecondOfDay = localMilliseconds - days * millisecondsPerDay
    let (year, month, day) = civilDate(fromDaysSinceEpoch: days)

    var result = pad(Int(min(max(year, 0), 9999)), width: 4)
    result += "-" + pad(month, width: 2) + "-" + pad(day, width: 2)
    result += "T" + pad(Int(millisecondOfDay / 3_600_000), width: 2)
    result += ":" + pad(Int(millisecondOfDay / 60_000 % 60), width: 2)
    result += ":" + pad(Int(millisecondOfDay / 1000 % 60), width: 2)
    result += "." + pad(Int(millisecondOfDay % 1000), width: 3)
    guard offsetMinutes != 0 else { return result + "Z" }
    let sign = offsetMinutes < 0 ? "-" : "+"
    let magnitude = abs(offsetMinutes)
    return result + sign + pad(magnitude / 60, width: 2) + ":" + pad(magnitude % 60, width: 2)
  }

  private static func floorDivide(_ value: Int64, _ divisor: Int64) -> Int64 {
    let quotient = value / divisor
    return value % divisor < 0 ? quotient - 1 : quotient
  }

  /// Howard Hinnant's `civil_from_days` for the proleptic Gregorian calendar.
  private static func civilDate(fromDaysSinceEpoch days: Int64) -> (Int64, Int, Int) {
    let shifted = days + 719_468
    let era = floorDivide(shifted, 146_097)
    let dayOfEra = shifted - era * 146_097
    let yearOfEra = (dayOfEra - dayOfEra / 1460 + dayOfEra / 36_524 - dayOfEra / 146_096) / 365
    let dayOfYear = dayOfEra - (365 * yearOfEra + yearOfEra / 4 - yearOfEra / 100)
    let monthIndex = (5 * dayOfYear + 2) / 153
    let day = Int(dayOfYear - (153 * monthIndex + 2) / 5 + 1)
    let month = Int(monthIndex < 10 ? monthIndex + 3 : monthIndex - 9)
    let year = yearOfEra + era * 400 + (month <= 2 ? 1 : 0)
    return (year, month, day)
  }

  private static func pad(_ value: Int, width: Int) -> String {
    let digits = String(value)
    return digits.count >= width
      ? digits : String(repeating: "0", count: width - digits.count) + digits
  }
}
