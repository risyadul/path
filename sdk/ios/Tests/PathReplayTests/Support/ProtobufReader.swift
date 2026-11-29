import Foundation

/// Test-only proto3 decoder, written independently of `ProtobufWriter`: it parses the wire
/// format into fields and decodes `ReplayChunk` by the field numbers in `replay.proto`.
struct ProtobufReader {
  struct Failure: Error, CustomStringConvertible {
    var description: String
  }

  enum Value: Equatable {
    case varint(UInt64)
    case fixed32(UInt32)
    case fixed64(UInt64)
    case bytes([UInt8])
  }

  static func fields(_ bytes: [UInt8]) throws -> [(Int, Value)] {
    var reader = ProtobufReader(bytes: bytes)
    var result: [(Int, Value)] = []
    while reader.offset < bytes.count {
      let key = try reader.varint()
      let field = Int(key >> 3)
      guard field > 0 else { throw Failure(description: "field 0") }
      switch key & 7 {
      case 0: result.append((field, .varint(try reader.varint())))
      case 1: result.append((field, .fixed64(try reader.littleEndian(8))))
      case 2:
        let length = Int(try reader.varint())
        result.append((field, .bytes(try reader.take(length))))
      case 5: result.append((field, .fixed32(UInt32(try reader.littleEndian(4)))))
      default: throw Failure(description: "wire type \(key & 7)")
      }
    }
    return result
  }

  private let bytes: [UInt8]
  private var offset = 0

  private init(bytes: [UInt8]) {
    self.bytes = bytes
  }

  private mutating func varint() throws -> UInt64 {
    var value: UInt64 = 0
    var shift: UInt64 = 0
    while true {
      guard offset < bytes.count, shift < 64 else { throw Failure(description: "varint") }
      let byte = bytes[offset]
      offset += 1
      value |= UInt64(byte & 0x7F) << shift
      if byte & 0x80 == 0 { return value }
      shift += 7
    }
  }

  private mutating func take(_ count: Int) throws -> [UInt8] {
    guard count >= 0, offset + count <= bytes.count else { throw Failure(description: "length") }
    defer { offset += count }
    return Array(bytes[offset..<(offset + count)])
  }

  private mutating func littleEndian(_ count: Int) throws -> UInt64 {
    try take(count).reversed().reduce(0) { ($0 << 8) | UInt64($1) }
  }
}

/// A decoded `ReplayChunk`, with only what the tests compare.
struct DecodedChunk: Equatable {
  struct Record: Equatable {
    var timestampMs: Int64 = 0
    /// Field number of the `kind` oneof member: 2 frame … 6 viewport.
    var kind = 0
    var fields: [Int: ProtobufReader.Value] = [:]
  }

  var schemaVersion: UInt64 = 0
  var sessionID = ""
  var anonymousID = ""
  var userID = ""
  var chunkIndex: UInt64 = 0
  var startedAtMs: Int64 = 0
  var endedAtMs: Int64 = 0
  var context: [Int: String] = [:]
  var records: [Record] = []

  init(_ data: Data) throws {
    for (field, value) in try ProtobufReader.fields([UInt8](data)) {
      switch (field, value) {
      case (1, .varint(let v)): schemaVersion = v
      case (2, .bytes(let b)): sessionID = String(decoding: b, as: UTF8.self)
      case (3, .bytes(let b)): anonymousID = String(decoding: b, as: UTF8.self)
      case (4, .bytes(let b)): userID = String(decoding: b, as: UTF8.self)
      case (5, .varint(let v)): chunkIndex = v
      case (6, .varint(let v)): startedAtMs = Int64(bitPattern: v)
      case (7, .varint(let v)): endedAtMs = Int64(bitPattern: v)
      case (8, .bytes(let b)):
        for (key, item) in try ProtobufReader.fields(b) {
          guard case .bytes(let text) = item else {
            throw ProtobufReader.Failure(description: "ctx")
          }
          context[key] = String(decoding: text, as: UTF8.self)
        }
      case (9, .bytes(let b)): records.append(try Self.record(b))
      default: throw ProtobufReader.Failure(description: "unexpected chunk field \(field)")
      }
    }
  }

  private static func record(_ bytes: [UInt8]) throws -> Record {
    var record = Record()
    for (field, value) in try ProtobufReader.fields(bytes) {
      switch (field, value) {
      case (1, .varint(let v)): record.timestampMs = Int64(bitPattern: v)
      case (2...6, .bytes(let b)):
        guard record.kind == 0 else { throw ProtobufReader.Failure(description: "two kinds") }
        record.kind = field
        for (key, item) in try ProtobufReader.fields(b) { record.fields[key] = item }
      default: throw ProtobufReader.Failure(description: "unexpected record field \(field)")
      }
    }
    return record
  }
}

extension ProtobufReader.Value {
  var string: String? {
    if case .bytes(let b) = self { return String(decoding: b, as: UTF8.self) }
    return nil
  }

  var float: Float? {
    if case .fixed32(let bits) = self { return Float(bitPattern: bits) }
    return nil
  }

  var uint: UInt64? {
    if case .varint(let v) = self { return v }
    return nil
  }
}
