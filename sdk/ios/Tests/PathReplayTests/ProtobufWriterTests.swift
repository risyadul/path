import Foundation
import PathCore
import Testing

@testable import PathReplay

@Suite("Replay protobuf writer")
struct ProtobufWriterTests {
  static let context = ReplayDeviceContext(
    appVersion: "1.2.3", appBuild: "45", osName: "iOS", osVersion: "18.0",
    deviceModel: "iPhone17,1", sdkName: "path-ios", sdkVersion: "0.1.0")

  static func sampleChunk() -> ReplayChunk {
    ReplayChunk(
      sessionID: "0190a000-0000-7000-8000-000000000001",
      anonymousID: "0190a000-0000-7000-8000-00000000000a", userID: "user-42", chunkIndex: 300,
      startedAtMs: 1_732_800_000_000, endedAtMs: 1_732_800_004_000, context: context,
      records: [
        ReplayRecord(
          timestampMs: 1_732_800_000_000, kind: .viewport(ReplayViewport(width: 393, height: 852))),
        ReplayRecord(
          timestampMs: 1_732_800_000_001,
          kind: .frame(
            ReplayFrame(
              image: Data([0xFF, 0xD8, 0x00, 0xFF, 0xD9]), format: .jpeg, widthPx: 360,
              heightPx: 780, pxPerPoint: 0.916))),
        ReplayRecord(
          timestampMs: 1_732_800_001_000,
          kind: .touch(ReplayTouch(phase: .down, x: 12.5, y: 300.25, pointerID: 0))),
        ReplayRecord(
          timestampMs: 1_732_800_002_000, kind: .screen(name: "Checkout", seq: 3)),
        ReplayRecord(
          timestampMs: 1_732_800_004_000,
          kind: .event(eventID: "0190a000-0000-7000-8000-0000000000ee", name: "Paid", type: "track")
        ),
      ])
  }

  @Test func roundTripsEveryRecordKind() throws {
    let chunk = Self.sampleChunk()
    let decoded = try DecodedChunk(chunk.encoded())
    #expect(decoded.schemaVersion == 1)
    #expect(decoded.sessionID == chunk.sessionID)
    #expect(decoded.anonymousID == chunk.anonymousID)
    #expect(decoded.userID == "user-42")
    #expect(decoded.chunkIndex == 300)
    #expect(decoded.startedAtMs == chunk.startedAtMs)
    #expect(decoded.endedAtMs == chunk.endedAtMs)
    #expect(
      decoded.context == [
        1: "1.2.3", 2: "45", 3: "iOS", 4: "18.0", 5: "iPhone17,1", 6: "path-ios", 7: "0.1.0",
      ])
    #expect(decoded.records.map(\.kind) == [6, 2, 3, 4, 5])
    #expect(decoded.records.map(\.timestampMs) == chunk.records.map(\.timestampMs))

    let viewport = decoded.records[0].fields
    #expect(viewport[1]?.float == 393)
    #expect(viewport[2]?.float == 852)
    #expect(viewport[3] == nil)  // portrait is the default 0, so it is omitted

    let frame = decoded.records[1].fields
    #expect(frame[1] == .bytes([0xFF, 0xD8, 0x00, 0xFF, 0xD9]))
    #expect(frame[2]?.uint == 2)  // IMAGE_FORMAT_JPEG
    #expect(frame[3]?.uint == 360)
    #expect(frame[4]?.uint == 780)
    #expect(frame[5]?.float == Float(0.916))

    let touch = decoded.records[2].fields
    #expect(touch[1]?.uint == 1)  // PHASE_DOWN
    #expect(touch[2]?.float == 12.5)
    #expect(touch[3]?.float == 300.25)
    #expect(touch[4] == nil)  // pointer 0 is the default

    let screen = decoded.records[3].fields
    #expect(screen[1]?.string == "Checkout")
    #expect(screen[2]?.uint == 3)

    let event = decoded.records[4].fields
    #expect(event[1]?.string == "0190a000-0000-7000-8000-0000000000ee")
    #expect(event[2]?.string == "Paid")
    #expect(event[3]?.string == "track")
  }

  @Test func landscapeViewportSetsOrientation() throws {
    let record = ReplayRecord(
      timestampMs: 1, kind: .viewport(ReplayViewport(width: 852, height: 393)))
    var chunk = Self.sampleChunk()
    chunk.records = [record]
    let decoded = try DecodedChunk(chunk.encoded())
    #expect(decoded.records[0].fields[3]?.uint == 1)
  }

  @Test func omitsDefaultScalarsButKeepsEmptyOneofMessages() throws {
    let chunk = ReplayChunk(
      sessionID: "", anonymousID: "", userID: "", chunkIndex: 0, startedAtMs: 0, endedAtMs: 0,
      context: ReplayDeviceContext(
        appVersion: "", appBuild: "", osName: "", osVersion: "", deviceModel: "", sdkName: "",
        sdkVersion: ""),
      records: [
        ReplayRecord(
          timestampMs: 0, kind: .touch(ReplayTouch(phase: .unspecified, x: 0, y: 0, pointerID: 0)))
      ])
    let bytes = [UInt8](chunk.encoded())
    // schema_version, an empty context, and one record holding an empty touch.
    #expect(bytes == [0x08, 0x01, 0x42, 0x00, 0x4A, 0x02, 0x1A, 0x00])
    let decoded = try DecodedChunk(chunk.encoded())
    #expect(decoded.records == [DecodedChunk.Record(timestampMs: 0, kind: 3, fields: [:])])
  }

  @Test func encodesNegativeInt64AsTenByteVarint() throws {
    var writer = ProtobufWriter()
    writer.int64(1, -1)
    #expect(writer.bytes == [0x08] + [UInt8](repeating: 0xFF, count: 9) + [0x01])
    let fields = try ProtobufReader.fields(writer.bytes)
    #expect(fields.first?.1 == .varint(UInt64.max))
  }

  @Test func writesNegativeZeroFloat() {
    var writer = ProtobufWriter()
    writer.float(2, -0.0)
    #expect(writer.bytes == [0x15, 0x00, 0x00, 0x00, 0x80])
  }

  @Test(arguments: [UInt64(0), 1, 127, 128, 300, 16_383, 16_384, UInt64(UInt32.max), UInt64.max])
  func varintsRoundTrip(value: UInt64) throws {
    var writer = ProtobufWriter()
    writer.uint64(7, value)
    let fields = try ProtobufReader.fields(writer.bytes)
    if value == 0 {
      #expect(fields.isEmpty)
    } else {
      #expect(fields.count == 1)
      #expect(fields[0].0 == 7)
      #expect(fields[0].1 == .varint(value))
      #expect(writer.bytes.count == 1 + ProtobufWriter.varintSize(value))
    }
  }

  @Test func encodesMultiByteUTF8Strings() throws {
    var writer = ProtobufWriter()
    writer.string(2, "Pembayaran ✓ 💳")
    let fields = try ProtobufReader.fields(writer.bytes)
    #expect(fields.first?.1.string == "Pembayaran ✓ 💳")
  }

  @Test func estimatedSizeIsAnUpperBound() {
    for record in Self.sampleChunk().records {
      var writer = ProtobufWriter()
      writer.message(9) { record.encode(into: &$0) }
      #expect(writer.bytes.count <= record.estimatedSize, "\(record.kind)")
    }
  }
}
