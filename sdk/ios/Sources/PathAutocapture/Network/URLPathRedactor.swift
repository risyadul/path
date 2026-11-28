import Foundation

/// Reduces a request URL to a path the event schema accepts: no query or fragment, no
/// whitespace, at most 1,024 characters, and identifier-like segments replaced with `:id`.
enum URLPathRedactor {
  static let placeholder = ":id"
  static let maxLength = 1024
  /// Segments at least this long that mix letters and digits are treated as tokens.
  static let tokenLength = 16
  /// Segments with at least this many digits are treated as IDs (`STT12345678`, `ab12cd34`).
  static let idDigits = 4

  static func path(of url: URL) -> String {
    let raw =
      URLComponents(url: url, resolvingAgainstBaseURL: true)?.percentEncodedPath ?? url.path
    return redact(raw)
  }

  static func redact(_ rawPath: String) -> String {
    var path = Substring(rawPath)
    if let end = path.firstIndex(where: { $0 == "?" || $0 == "#" }) {
      path = path[..<end]
    }
    let segments = path.split(separator: "/", omittingEmptySubsequences: false).map {
      segment -> Substring in
      isIdentifier(segment) ? Substring(placeholder) : segment
    }
    var result = segments.joined(separator: "/").filter { !$0.isWhitespace }
    // The schema rejects a path starting with `//`.
    while result.hasPrefix("/") {
      result.removeFirst()
    }
    result = "/" + result
    guard result.unicodeScalars.count > maxLength else { return result }
    return String(String.UnicodeScalarView(result.unicodeScalars.prefix(maxLength)))
  }

  static func isIdentifier(_ segment: Substring) -> Bool {
    guard !segment.isEmpty else { return false }
    if segment.contains("@") || segment.range(of: "%40", options: .caseInsensitive) != nil {
      return true  // email address
    }
    let digits = segment.reduce(0) { $1.isASCII && $1.isNumber ? $0 + 1 : $0 }
    if digits == segment.count || digits >= idDigits || isUUID(segment) {
      return true
    }
    let hasLetter = segment.contains { $0.isASCII && $0.isLetter }
    return segment.count >= tokenLength && digits > 0 && hasLetter
  }

  private static func isUUID(_ segment: Substring) -> Bool {
    guard segment.count == 36 else { return false }
    for (offset, character) in segment.enumerated() {
      let isDashPosition = [8, 13, 18, 23].contains(offset)
      if isDashPosition ? character != "-" : !character.isHexDigit { return false }
    }
    return true
  }
}
