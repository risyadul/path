import Foundation

/// Whole-string regular expression match (`Regex` needs iOS 16; the package targets iOS 15).
func fullyMatches(_ value: String, _ pattern: String) -> Bool {
  guard let regex = try? NSRegularExpression(pattern: "^(?:\(pattern))$") else { return false }
  return regex.firstMatch(in: value, range: NSRange(value.startIndex..., in: value)) != nil
}
