/*
 * Decoder for spec/replay/v1/replay.proto ReplayChunk messages. The API
 * streams chunks with Content-Encoding: gzip, so the browser hands us plain
 * protobuf bytes. Field numbers mirror the .proto file; unknown fields are
 * skipped so newer SDKs keep working. No generated code, no dependency.
 */

export const IMAGE_FORMAT = { unspecified: 0, webp: 1, jpeg: 2 } as const

export const TOUCH_PHASE = {
  unspecified: 0,
  down: 1,
  move: 2,
  up: 3,
  cancel: 4,
} as const

export type Frame = {
  kind: "frame"
  tMs: number
  /** Aliases the decoded buffer; empty for a secure window. */
  image: Uint8Array
  format: number
  widthPx: number
  heightPx: number
  pxPerDp: number
  /** A window the SDK must not capture: show a placeholder instead. */
  secure: boolean
}

export type Touch = {
  kind: "touch"
  tMs: number
  phase: number
  xDp: number
  yDp: number
  pointerId: number
}

export type ScreenChange = {
  kind: "screen"
  tMs: number
  name: string
  seq: number
}

export type EventMarker = {
  kind: "event"
  tMs: number
  eventId: string
  name: string
  type: string
}

export type Viewport = {
  kind: "viewport"
  tMs: number
  widthDp: number
  heightDp: number
  orientation: number
}

/** A oneof member this decoder does not know (a newer SDK); kept so record indexes match the server's. */
export type UnknownRecord = { kind: "unknown"; tMs: number }

export type ReplayRecord =
  Frame | Touch | ScreenChange | EventMarker | Viewport | UnknownRecord

export type ReplayChunk = {
  schemaVersion: number
  sessionId: string
  anonymousId: string
  userId: string
  chunkIndex: number
  startedAtMs: number
  endedAtMs: number
  context: {
    appVersion: string
    appBuild: string
    osName: string
    osVersion: string
    deviceModel: string
    sdkName: string
    sdkVersion: string
  }
  /** Every record in order, as the server indexes them. */
  records: ReplayRecord[]
}

export class ReplayDecodeError extends Error {
  constructor(message: string) {
    super(`Replay chunk: ${message}`)
    this.name = "ReplayDecodeError"
  }
}

const WIRE_VARINT = 0
const WIRE_FIXED64 = 1
const WIRE_BYTES = 2
const WIRE_FIXED32 = 5

const utf8 = new TextDecoder("utf-8", { fatal: true })

/** A cursor over one message's bytes. */
class Reader {
  private pos: number
  private readonly view: DataView

  constructor(
    private readonly bytes: Uint8Array,
    start = 0,
    private readonly end = bytes.length,
  ) {
    this.pos = start
    this.view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
  }

  done() {
    return this.pos >= this.end
  }

  /** Reads a varint as a JavaScript number (exact up to 2^53). */
  varint(): number {
    let result = 0
    let multiplier = 1
    for (let i = 0; i < 10; i += 1) {
      if (this.pos >= this.end) throw new ReplayDecodeError("truncated varint")
      const byte = this.bytes[this.pos] ?? 0
      this.pos += 1
      result += (byte & 0x7f) * multiplier
      if (byte < 0x80) return result
      multiplier *= 128
    }
    throw new ReplayDecodeError("varint longer than ten bytes")
  }

  /** Reads an int32, int64 or enum varint; negative values use ten bytes. */
  signed(): number {
    const value = this.varint()
    return value >= 2 ** 63 ? value - 2 ** 64 : value
  }

  fixed32(): number {
    if (this.pos + 4 > this.end)
      throw new ReplayDecodeError("truncated fixed32")
    const value = this.view.getFloat32(this.pos, true)
    this.pos += 4
    return value
  }

  bytesField(): [number, number] {
    const length = this.varint()
    const start = this.pos
    if (length > this.end - start)
      throw new ReplayDecodeError("length runs past the message")
    this.pos += length
    return [start, start + length]
  }

  skip(wire: number) {
    switch (wire) {
      case WIRE_VARINT:
        this.varint()
        return
      case WIRE_FIXED64:
        if (this.pos + 8 > this.end)
          throw new ReplayDecodeError("truncated fixed64")
        this.pos += 8
        return
      case WIRE_BYTES:
        this.bytesField()
        return
      case WIRE_FIXED32:
        if (this.pos + 4 > this.end)
          throw new ReplayDecodeError("truncated fixed32")
        this.pos += 4
        return
      default:
        throw new ReplayDecodeError(`unsupported wire type ${String(wire)}`)
    }
  }

  /** Calls visit for each field; visit returns false to skip the value. */
  fields(visit: (field: number, wire: number, reader: Reader) => boolean) {
    while (!this.done()) {
      const tag = this.varint()
      const field = Math.floor(tag / 8)
      const wire = tag % 8
      if (field === 0) throw new ReplayDecodeError("field number 0")
      if (!visit(field, wire, this)) this.skip(wire)
    }
  }

  sub(): Reader {
    const [start, end] = this.bytesField()
    return new Reader(this.bytes, start, end)
  }

  string(): string {
    const [start, end] = this.bytesField()
    try {
      return utf8.decode(this.bytes.subarray(start, end))
    } catch {
      throw new ReplayDecodeError("string is not valid UTF-8")
    }
  }

  slice(): Uint8Array {
    const [start, end] = this.bytesField()
    return this.bytes.subarray(start, end)
  }
}

function expect(wire: number, want: number, name: string) {
  if (wire !== want)
    throw new ReplayDecodeError(`${name} has wire type ${String(wire)}`)
}

function decodeFrame(reader: Reader, tMs: number): Frame {
  const frame: Frame = {
    kind: "frame",
    tMs,
    image: new Uint8Array(),
    format: 0,
    widthPx: 0,
    heightPx: 0,
    pxPerDp: 0,
    secure: false,
  }
  reader.fields((field, wire, r) => {
    switch (field) {
      case 1:
        expect(wire, WIRE_BYTES, "frame image")
        frame.image = r.slice()
        return true
      case 2:
        expect(wire, WIRE_VARINT, "frame format")
        frame.format = r.signed()
        return true
      case 3:
        expect(wire, WIRE_VARINT, "frame width")
        frame.widthPx = r.varint()
        return true
      case 4:
        expect(wire, WIRE_VARINT, "frame height")
        frame.heightPx = r.varint()
        return true
      case 5:
        expect(wire, WIRE_FIXED32, "frame px_per_dp")
        frame.pxPerDp = r.fixed32()
        return true
    }
    return false
  })
  frame.secure =
    frame.image.length === 0 && frame.format === IMAGE_FORMAT.unspecified
  return frame
}

function decodeTouch(reader: Reader, tMs: number): Touch {
  const touch: Touch = {
    kind: "touch",
    tMs,
    phase: 0,
    xDp: 0,
    yDp: 0,
    pointerId: 0,
  }
  reader.fields((field, wire, r) => {
    switch (field) {
      case 1:
        expect(wire, WIRE_VARINT, "touch phase")
        touch.phase = r.signed()
        return true
      case 2:
        expect(wire, WIRE_FIXED32, "touch x")
        touch.xDp = r.fixed32()
        return true
      case 3:
        expect(wire, WIRE_FIXED32, "touch y")
        touch.yDp = r.fixed32()
        return true
      case 4:
        expect(wire, WIRE_VARINT, "touch pointer")
        touch.pointerId = r.varint()
        return true
    }
    return false
  })
  return touch
}

function decodeScreen(reader: Reader, tMs: number): ScreenChange {
  const screen: ScreenChange = { kind: "screen", tMs, name: "", seq: 0 }
  reader.fields((field, wire, r) => {
    if (field === 1) {
      expect(wire, WIRE_BYTES, "screen name")
      screen.name = r.string()
      return true
    }
    if (field === 2) {
      expect(wire, WIRE_VARINT, "screen seq")
      screen.seq = r.varint()
      return true
    }
    return false
  })
  return screen
}

function decodeEvent(reader: Reader, tMs: number): EventMarker {
  const event: EventMarker = {
    kind: "event",
    tMs,
    eventId: "",
    name: "",
    type: "",
  }
  reader.fields((field, wire, r) => {
    const key = (["eventId", "name", "type"] as const)[field - 1]
    if (!key) return false
    expect(wire, WIRE_BYTES, "event marker")
    event[key] = r.string()
    return true
  })
  return event
}

function decodeViewport(reader: Reader, tMs: number): Viewport {
  const viewport: Viewport = {
    kind: "viewport",
    tMs,
    widthDp: 0,
    heightDp: 0,
    orientation: 0,
  }
  reader.fields((field, wire, r) => {
    switch (field) {
      case 1:
        expect(wire, WIRE_FIXED32, "viewport width")
        viewport.widthDp = r.fixed32()
        return true
      case 2:
        expect(wire, WIRE_FIXED32, "viewport height")
        viewport.heightDp = r.fixed32()
        return true
      case 3:
        expect(wire, WIRE_VARINT, "viewport orientation")
        viewport.orientation = r.varint()
        return true
    }
    return false
  })
  return viewport
}

function decodeRecord(reader: Reader): ReplayRecord {
  let tMs = 0
  let body: { field: number; reader: Reader } | null = null
  reader.fields((field, wire, r) => {
    if (field === 1) {
      expect(wire, WIRE_VARINT, "record t_ms")
      tMs = r.signed()
      return true
    }
    if (field >= 2 && field <= 6) {
      expect(wire, WIRE_BYTES, "record kind")
      // A later oneof member replaces an earlier one.
      body = { field, reader: r.sub() }
      return true
    }
    return false
  })
  const found = body as { field: number; reader: Reader } | null
  if (!found) return { kind: "unknown", tMs }
  switch (found.field) {
    case 2:
      return decodeFrame(found.reader, tMs)
    case 3:
      return decodeTouch(found.reader, tMs)
    case 4:
      return decodeScreen(found.reader, tMs)
    case 5:
      return decodeEvent(found.reader, tMs)
    default:
      return decodeViewport(found.reader, tMs)
  }
}

export function decodeReplayChunk(input: Uint8Array): ReplayChunk {
  const chunk: ReplayChunk = {
    schemaVersion: 0,
    sessionId: "",
    anonymousId: "",
    userId: "",
    chunkIndex: 0,
    startedAtMs: 0,
    endedAtMs: 0,
    context: {
      appVersion: "",
      appBuild: "",
      osName: "",
      osVersion: "",
      deviceModel: "",
      sdkName: "",
      sdkVersion: "",
    },
    records: [],
  }
  const contextKeys = [
    "appVersion",
    "appBuild",
    "osName",
    "osVersion",
    "deviceModel",
    "sdkName",
    "sdkVersion",
  ] as const
  new Reader(input).fields((field, wire, r) => {
    switch (field) {
      case 1:
        expect(wire, WIRE_VARINT, "schema_version")
        chunk.schemaVersion = r.varint()
        return true
      case 2:
        expect(wire, WIRE_BYTES, "session_id")
        chunk.sessionId = r.string()
        return true
      case 3:
        expect(wire, WIRE_BYTES, "anonymous_id")
        chunk.anonymousId = r.string()
        return true
      case 4:
        expect(wire, WIRE_BYTES, "user_id")
        chunk.userId = r.string()
        return true
      case 5:
        expect(wire, WIRE_VARINT, "chunk_index")
        chunk.chunkIndex = r.varint()
        return true
      case 6:
        expect(wire, WIRE_VARINT, "started_at_ms")
        chunk.startedAtMs = r.signed()
        return true
      case 7:
        expect(wire, WIRE_VARINT, "ended_at_ms")
        chunk.endedAtMs = r.signed()
        return true
      case 8:
        expect(wire, WIRE_BYTES, "context")
        r.sub().fields((key, keyWire, contextReader) => {
          const name = contextKeys[key - 1]
          if (!name) return false
          expect(keyWire, WIRE_BYTES, "context value")
          chunk.context[name] = contextReader.string()
          return true
        })
        return true
      case 9: {
        expect(wire, WIRE_BYTES, "records")
        chunk.records.push(decodeRecord(r.sub()))
        return true
      }
    }
    return false
  })
  if (chunk.schemaVersion !== 1) {
    throw new ReplayDecodeError(
      `schema_version ${String(chunk.schemaVersion)} is not supported`,
    )
  }
  return chunk
}
