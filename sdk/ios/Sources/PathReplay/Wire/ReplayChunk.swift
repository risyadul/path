import Foundation
import PathCore

/// `path.replay.v1.ReplayChunk` and its records, encoded by hand so the SDK has no protobuf
/// dependency. Field numbers follow `spec/replay/v1/replay.proto`.
struct ReplayChunk: Equatable, Sendable {
  static let schemaVersion: UInt32 = 1

  var sessionID: String
  var anonymousID: String
  var userID: String
  var chunkIndex: UInt64
  var startedAtMs: Int64
  var endedAtMs: Int64
  var context: ReplayDeviceContext
  /// Ordered by `timestampMs`.
  var records: [ReplayRecord]

  func encoded() -> Data {
    let estimate = records.reduce(256) { $0 + $1.estimatedSize }
    var writer = ProtobufWriter(capacity: estimate)
    writer.uint32(1, Self.schemaVersion)
    writer.string(2, sessionID)
    writer.string(3, anonymousID)
    writer.string(4, userID)
    writer.uint64(5, chunkIndex)
    writer.int64(6, startedAtMs)
    writer.int64(7, endedAtMs)
    writer.message(8) { context.encode(into: &$0) }
    for record in records {
      writer.message(9) { record.encode(into: &$0) }
    }
    return writer.data
  }
}

extension ReplayDeviceContext {
  func encode(into writer: inout ProtobufWriter) {
    writer.string(1, appVersion)
    writer.string(2, appBuild)
    writer.string(3, osName)
    writer.string(4, osVersion)
    writer.string(5, deviceModel)
    writer.string(6, sdkName)
    writer.string(7, sdkVersion)
  }
}

struct ReplayRecord: Equatable, Sendable {
  enum Kind: Equatable, Sendable {
    case frame(ReplayFrame)
    case touch(ReplayTouch)
    case screen(name: String, seq: UInt64)
    case event(eventID: String, name: String, type: String)
    case viewport(ReplayViewport)
  }

  /// Unix epoch milliseconds.
  var timestampMs: Int64
  var kind: Kind

  /// Upper bound of the encoded size, used to cut chunks without encoding them.
  var estimatedSize: Int {
    switch kind {
    case .frame(let frame): return frame.image.count + 48
    case .touch: return 40
    case .screen(let name, _): return name.utf8.count + 32
    case .event(let id, let name, let type):
      return id.utf8.count + name.utf8.count + type.utf8.count + 40
    case .viewport: return 40
    }
  }

  func encode(into writer: inout ProtobufWriter) {
    writer.int64(1, timestampMs)
    switch kind {
    case .frame(let frame):
      writer.message(2) { frame.encode(into: &$0) }
    case .touch(let touch):
      writer.message(3) { touch.encode(into: &$0) }
    case .screen(let name, let seq):
      writer.message(4) {
        $0.string(1, name)
        $0.uint64(2, seq)
      }
    case .event(let eventID, let name, let type):
      writer.message(5) {
        $0.string(1, eventID)
        $0.string(2, name)
        $0.string(3, type)
      }
    case .viewport(let viewport):
      writer.message(6) { viewport.encode(into: &$0) }
    }
  }
}

struct ReplayFrame: Equatable, Sendable {
  enum Format: Int32, Sendable {
    case unspecified = 0
    case webp = 1
    case jpeg = 2
  }

  var image: Data
  var format: Format
  var widthPx: UInt32
  var heightPx: UInt32
  /// Image pixels per point of the viewport.
  var pxPerPoint: Float

  func encode(into writer: inout ProtobufWriter) {
    writer.bytes(1, image)
    writer.enumValue(2, format.rawValue)
    writer.uint32(3, widthPx)
    writer.uint32(4, heightPx)
    writer.float(5, pxPerPoint)
  }
}

struct ReplayTouch: Equatable, Sendable {
  enum Phase: Int32, Sendable {
    case unspecified = 0
    case down = 1
    case move = 2
    case up = 3
    case cancel = 4
  }

  var phase: Phase
  /// Points relative to the viewport's top-left corner.
  var x: Float
  var y: Float
  var pointerID: UInt32

  func encode(into writer: inout ProtobufWriter) {
    writer.enumValue(1, phase.rawValue)
    writer.float(2, x)
    writer.float(3, y)
    writer.uint32(4, pointerID)
  }
}

struct ReplayViewport: Equatable, Sendable {
  var width: Float
  var height: Float

  /// 0 = portrait, 1 = landscape.
  var orientation: UInt32 { width > height ? 1 : 0 }

  func encode(into writer: inout ProtobufWriter) {
    writer.float(1, width)
    writer.float(2, height)
    writer.uint32(3, orientation)
  }
}
