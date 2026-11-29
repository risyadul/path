import Foundation

/// Proto3 binary encoding for the field types `replay.proto` uses. Scalars equal to their
/// default are omitted, as proto3 requires; embedded messages are always written, so a `oneof`
/// member holding an all-default message is still present.
struct ProtobufWriter {
  private enum WireType: UInt64 {
    case varint = 0
    case fixed32 = 5
    case lengthDelimited = 2
  }

  private(set) var bytes: [UInt8] = []

  init(capacity: Int = 0) {
    bytes.reserveCapacity(capacity)
  }

  var data: Data { Data(bytes) }

  mutating func uint64(_ field: Int, _ value: UInt64) {
    guard value != 0 else { return }
    tag(field, .varint)
    varint(value)
  }

  mutating func uint32(_ field: Int, _ value: UInt32) {
    uint64(field, UInt64(value))
  }

  /// `int64` uses the two's complement varint, so negative values take ten bytes.
  mutating func int64(_ field: Int, _ value: Int64) {
    uint64(field, UInt64(bitPattern: value))
  }

  /// Enums are encoded as `int32` varints.
  mutating func enumValue(_ field: Int, _ value: Int32) {
    uint64(field, UInt64(bitPattern: Int64(value)))
  }

  /// Negative zero has a non-zero bit pattern, so it is written like other values.
  mutating func float(_ field: Int, _ value: Float) {
    let bits = value.bitPattern
    guard bits != 0 else { return }
    tag(field, .fixed32)
    for shift in stride(from: 0, to: 32, by: 8) {
      bytes.append(UInt8(truncatingIfNeeded: bits >> UInt32(shift)))
    }
  }

  mutating func string(_ field: Int, _ value: String) {
    guard !value.isEmpty else { return }
    lengthDelimited(field, Array(value.utf8))
  }

  mutating func bytes(_ field: Int, _ value: Data) {
    guard !value.isEmpty else { return }
    tag(field, .lengthDelimited)
    varint(UInt64(value.count))
    bytes.append(contentsOf: value)
  }

  mutating func message(_ field: Int, _ build: (inout ProtobufWriter) -> Void) {
    var nested = ProtobufWriter()
    build(&nested)
    lengthDelimited(field, nested.bytes)
  }

  private mutating func lengthDelimited(_ field: Int, _ payload: [UInt8]) {
    tag(field, .lengthDelimited)
    varint(UInt64(payload.count))
    bytes.append(contentsOf: payload)
  }

  private mutating func tag(_ field: Int, _ wireType: WireType) {
    varint(UInt64(field) << 3 | wireType.rawValue)
  }

  private mutating func varint(_ value: UInt64) {
    var value = value
    while value >= 0x80 {
      bytes.append(UInt8(truncatingIfNeeded: value) | 0x80)
      value >>= 7
    }
    bytes.append(UInt8(value))
  }

  /// Encoded size of a varint, for size estimates.
  static func varintSize(_ value: UInt64) -> Int {
    var size = 1
    var value = value >> 7
    while value != 0 {
      size += 1
      value >>= 7
    }
    return size
  }
}
