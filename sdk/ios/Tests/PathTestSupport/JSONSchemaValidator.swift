import Foundation

/// A minimal JSON Schema 2020-12 validator covering exactly the keywords used by
/// `spec/schema/v1` and its conformance schemas: `$ref` (relative files and JSON Pointer
/// fragments), `type`, `enum`, `const`, string length, `pattern`, `format` (`uuid`,
/// `date-time`), numeric bounds, object keywords including `unevaluatedProperties`, array
/// keywords, `allOf` and `if`/`then`/`else`. Unsupported keywords make validation fail loudly.
package final class JSONSchemaValidator {
  package struct Failure: CustomStringConvertible, Equatable {
    package let location: String
    package let keyword: String
    package var description: String { "\(location.isEmpty ? "/" : location): \(keyword)" }
  }

  private struct Evaluation {
    var failures: [Failure] = []
    var evaluated: Set<String> = []
    var isValid: Bool { failures.isEmpty }
  }

  private static let ignored: Set<String> = [
    "$schema", "$id", "$defs", "title", "description", "examples",
  ]
  private static let supported: Set<String> = [
    "$ref", "type", "enum", "const", "minLength", "maxLength", "pattern", "format", "minimum",
    "maximum", "exclusiveMinimum", "required", "properties", "additionalProperties",
    "propertyNames", "minProperties", "maxProperties", "unevaluatedProperties", "items",
    "prefixItems", "minItems", "maxItems", "uniqueItems", "allOf", "if", "then", "else",
  ]

  private var documents: [String: Any] = [:]

  package init(directory: URL) throws {
    let enumerator = FileManager.default.enumerator(at: directory, includingPropertiesForKeys: nil)
    while let url = enumerator?.nextObject() as? URL {
      guard url.pathExtension == "json" else { continue }
      let document = try JSONSerialization.jsonObject(with: Data(contentsOf: url))
      guard let id = (document as? [String: Any])?["$id"] as? String else { continue }
      documents[id] = document
    }
  }

  package func validate(_ instance: Any, schemaID: String) -> [Failure] {
    guard let schema = documents[schemaID], let base = URL(string: schemaID) else {
      return [Failure(location: "", keyword: "unknown schema \(schemaID)")]
    }
    return evaluate(schema, base: base, instance: instance, at: "").failures
  }

  package func validate(json data: Data, schemaID: String) throws -> [Failure] {
    try validate(
      JSONSerialization.jsonObject(with: data, options: .fragmentsAllowed), schemaID: schemaID)
  }

  // MARK: Evaluation

  private func evaluate(_ schema: Any, base: URL, instance: Any, at path: String) -> Evaluation {
    var result = Evaluation()
    if let flag = schema as? Bool {
      if !flag { result.failures.append(Failure(location: path, keyword: "false")) }
      return result
    }
    guard let schema = schema as? [String: Any] else {
      return Evaluation(failures: [Failure(location: path, keyword: "invalid schema")])
    }
    for key in schema.keys where !Self.supported.contains(key) && !Self.ignored.contains(key) {
      result.failures.append(Failure(location: path, keyword: "unsupported keyword \(key)"))
    }
    let base = (schema["$id"] as? String).flatMap { URL(string: $0, relativeTo: base) } ?? base

    if let reference = schema["$ref"] as? String {
      merge(resolve(reference, base: base, instance: instance, at: path), into: &result)
    }
    checkGeneric(schema, instance: instance, at: path, into: &result)
    if let string = instance as? String, !isNumber(instance) {
      checkString(schema, string, at: path, into: &result)
    }
    if let number = number(instance) {
      checkNumber(schema, number, at: path, into: &result)
    }
    if let object = instance as? [String: Any] {
      checkObject(schema, object, base: base, at: path, into: &result)
    }
    if let array = instance as? [Any] {
      checkArray(schema, array, base: base, at: path, into: &result)
    }
    for subschema in schema["allOf"] as? [Any] ?? [] {
      merge(evaluate(subschema, base: base, instance: instance, at: path), into: &result)
    }
    if let condition = schema["if"] {
      let test = evaluate(condition, base: base, instance: instance, at: path)
      if test.isValid { result.evaluated.formUnion(test.evaluated) }
      if let branch = test.isValid ? schema["then"] : schema["else"] {
        merge(evaluate(branch, base: base, instance: instance, at: path), into: &result)
      }
    }
    if let object = instance as? [String: Any], let unevaluated = schema["unevaluatedProperties"] {
      for (name, value) in object where !result.evaluated.contains(name) {
        let child = evaluate(
          unevaluated, base: base, instance: value, at: path + "/" + escape(name))
        if child.isValid {
          result.evaluated.insert(name)
        } else {
          result.failures.append(
            Failure(location: path + "/" + escape(name), keyword: "unevaluatedProperties"))
        }
      }
    }
    return result
  }

  private func merge(_ other: Evaluation, into result: inout Evaluation) {
    result.failures += other.failures
    if other.isValid { result.evaluated.formUnion(other.evaluated) }
  }

  private func resolve(_ reference: String, base: URL, instance: Any, at path: String) -> Evaluation
  {
    guard let url = URL(string: reference, relativeTo: base)?.absoluteURL,
      var components = URLComponents(url: url, resolvingAgainstBaseURL: false)
    else { return Evaluation(failures: [Failure(location: path, keyword: "bad $ref")]) }
    let fragment = components.fragment ?? ""
    components.fragment = nil
    guard let documentID = components.string, var target = documents[documentID],
      let documentURL = URL(string: documentID)
    else {
      return Evaluation(failures: [Failure(location: path, keyword: "unresolved $ref \(reference)")]
      )
    }
    for token in fragment.split(separator: "/") {
      let key = token.replacingOccurrences(of: "~1", with: "/").replacingOccurrences(
        of: "~0", with: "~")
      guard let next = (target as? [String: Any])?[key] else {
        return Evaluation(failures: [
          Failure(location: path, keyword: "unresolved $ref \(reference)")
        ])
      }
      target = next
    }
    return evaluate(target, base: documentURL, instance: instance, at: path)
  }

  private func checkGeneric(
    _ schema: [String: Any], instance: Any, at path: String, into result: inout Evaluation
  ) {
    if let types = schema["type"] {
      let allowed = (types as? [String]) ?? [types as? String ?? ""]
      if !allowed.contains(where: { matches(type: $0, instance) }) {
        result.failures.append(Failure(location: path, keyword: "type"))
      }
    }
    if let options = schema["enum"] as? [Any], !options.contains(where: { equal($0, instance) }) {
      result.failures.append(Failure(location: path, keyword: "enum"))
    }
    if let constant = schema["const"], !equal(constant, instance) {
      result.failures.append(Failure(location: path, keyword: "const"))
    }
  }

  private func checkString(
    _ schema: [String: Any], _ string: String, at path: String, into result: inout Evaluation
  ) {
    let length = string.unicodeScalars.count
    if let minimum = schema["minLength"] as? Int, length < minimum {
      result.failures.append(Failure(location: path, keyword: "minLength"))
    }
    if let maximum = schema["maxLength"] as? Int, length > maximum {
      result.failures.append(Failure(location: path, keyword: "maxLength"))
    }
    if let pattern = schema["pattern"] as? String, !Self.search(pattern, in: string) {
      result.failures.append(Failure(location: path, keyword: "pattern"))
    }
    if let format = schema["format"] as? String, !Self.conforms(string, to: format) {
      result.failures.append(Failure(location: path, keyword: "format"))
    }
  }

  private func checkNumber(
    _ schema: [String: Any], _ number: Double, at path: String, into result: inout Evaluation
  ) {
    if let minimum = (schema["minimum"] as? NSNumber)?.doubleValue, number < minimum {
      result.failures.append(Failure(location: path, keyword: "minimum"))
    }
    if let maximum = (schema["maximum"] as? NSNumber)?.doubleValue, number > maximum {
      result.failures.append(Failure(location: path, keyword: "maximum"))
    }
    if let minimum = (schema["exclusiveMinimum"] as? NSNumber)?.doubleValue, number <= minimum {
      result.failures.append(Failure(location: path, keyword: "exclusiveMinimum"))
    }
  }

  private func checkObject(
    _ schema: [String: Any], _ object: [String: Any], base: URL, at path: String,
    into result: inout Evaluation
  ) {
    for name in schema["required"] as? [String] ?? [] where object[name] == nil {
      result.failures.append(Failure(location: path, keyword: "required"))
    }
    if let minimum = schema["minProperties"] as? Int, object.count < minimum {
      result.failures.append(Failure(location: path, keyword: "minProperties"))
    }
    if let maximum = schema["maxProperties"] as? Int, object.count > maximum {
      result.failures.append(Failure(location: path, keyword: "maxProperties"))
    }
    if let names = schema["propertyNames"] {
      // Each name is validated as a string instance against the whole subschema; failures are
      // reported at the object, prefixed like the collector's `propertyNames/<keyword>`.
      for name in object.keys {
        for failure in evaluate(names, base: base, instance: name, at: path).failures {
          result.failures.append(
            Failure(location: path, keyword: "propertyNames/" + failure.keyword))
        }
      }
    }
    let properties = schema["properties"] as? [String: Any] ?? [:]
    for (name, value) in object {
      let childPath = path + "/" + escape(name)
      if let subschema = properties[name] {
        let child = evaluate(subschema, base: base, instance: value, at: childPath)
        result.failures += child.failures
        result.evaluated.insert(name)
      } else if let additional = schema["additionalProperties"] {
        let child = evaluate(additional, base: base, instance: value, at: childPath)
        if child.isValid {
          result.evaluated.insert(name)
        } else if additional as? Bool == false {
          result.failures.append(Failure(location: path, keyword: "additionalProperties"))
        } else {
          result.failures += child.failures
        }
      }
    }
  }

  private func checkArray(
    _ schema: [String: Any], _ array: [Any], base: URL, at path: String,
    into result: inout Evaluation
  ) {
    if let minimum = schema["minItems"] as? Int, array.count < minimum {
      result.failures.append(Failure(location: path, keyword: "minItems"))
    }
    if let maximum = schema["maxItems"] as? Int, array.count > maximum {
      result.failures.append(Failure(location: path, keyword: "maxItems"))
    }
    if schema["uniqueItems"] as? Bool == true {
      for (index, item) in array.enumerated()
      where array[..<index].contains(where: { equal($0, item) }) {
        result.failures.append(Failure(location: path, keyword: "uniqueItems"))
      }
    }
    let prefix = schema["prefixItems"] as? [Any] ?? []
    for (index, item) in array.enumerated() {
      guard let subschema = index < prefix.count ? prefix[index] : schema["items"] else { continue }
      result.failures +=
        evaluate(subschema, base: base, instance: item, at: "\(path)/\(index)").failures
    }
  }

  // MARK: Values

  private func isBoolean(_ value: Any) -> Bool {
    guard let number = value as? NSNumber else { return false }
    return CFGetTypeID(number) == CFBooleanGetTypeID()
  }

  private func isNumber(_ value: Any) -> Bool {
    value is NSNumber && !isBoolean(value)
  }

  private func number(_ value: Any) -> Double? {
    isNumber(value) ? (value as? NSNumber)?.doubleValue : nil
  }

  private func matches(type: String, _ value: Any) -> Bool {
    switch type {
    case "object": return value is [String: Any]
    case "array": return value is [Any]
    case "string": return value is String && !isNumber(value)
    case "boolean": return isBoolean(value)
    case "null": return value is NSNull
    case "number": return isNumber(value)
    case "integer": return number(value).map { $0.rounded() == $0 } ?? false
    default: return false
    }
  }

  private func equal(_ lhs: Any, _ rhs: Any) -> Bool {
    if isBoolean(lhs) || isBoolean(rhs) {
      return isBoolean(lhs) && isBoolean(rhs) && (lhs as? Bool) == (rhs as? Bool)
    }
    if let left = number(lhs), let right = number(rhs) { return left == right }
    if let left = lhs as? String, let right = rhs as? String { return left == right }
    if lhs is NSNull, rhs is NSNull { return true }
    return (lhs as? NSObject)?.isEqual(rhs) ?? false
  }

  private func escape(_ name: String) -> String {
    name.replacingOccurrences(of: "~", with: "~0").replacingOccurrences(of: "/", with: "~1")
  }

  /// ECMAScript `RegExp.test` semantics: an unanchored search.
  private static func search(_ pattern: String, in string: String) -> Bool {
    guard let regex = try? NSRegularExpression(pattern: pattern) else { return false }
    let range = NSRange(string.startIndex..., in: string)
    return regex.firstMatch(in: string, range: range) != nil
  }

  private static func conforms(_ string: String, to format: String) -> Bool {
    switch format {
    case "uuid":
      return search(
        "^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$", in: string)
    case "date-time":
      return isDateTime(string)
    default:
      return true
    }
  }

  /// RFC 3339 `date-time`, including calendar and offset range checks.
  private static func isDateTime(_ string: String) -> Bool {
    let pattern =
      #"^(\d{4})-(\d{2})-(\d{2})[Tt](\d{2}):(\d{2}):(\d{2})(\.\d+)?([Zz]|([+-])(\d{2}):(\d{2}))$"#
    guard let regex = try? NSRegularExpression(pattern: pattern),
      let match = regex.firstMatch(in: string, range: NSRange(string.startIndex..., in: string))
    else { return false }
    func field(_ index: Int) -> Int? {
      Range(match.range(at: index), in: string).flatMap { Int(string[$0]) }
    }
    guard let year = field(1), let month = field(2), let day = field(3), let hour = field(4),
      let minute = field(5), let second = field(6), (1...12).contains(month)
    else { return false }
    let isLeap = year % 4 == 0 && (year % 100 != 0 || year % 400 == 0)
    let monthDays = [31, isLeap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31]
    guard (1...monthDays[month - 1]).contains(day), hour < 24, minute < 60, second <= 60 else {
      return false
    }
    if let offsetHour = field(10), let offsetMinute = field(11) {
      return offsetHour < 24 && offsetMinute < 60
    }
    return true
  }
}
