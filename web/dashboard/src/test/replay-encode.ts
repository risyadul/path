import type { ReplayChunk, ReplayRecord } from "@/lib/replay/decode"

/*
 * Encodes ReplayChunk messages the way the SDK writers do (proto3 defaults
 * skipped), for tests and the fake-data screenshots. Mirrors
 * server/internal/replaywire/encode.go.
 */

function varint(out: number[], value: number) {
  let v = value < 0 ? 2 ** 64 + value : value
  while (v >= 128) {
    out.push((v % 128) | 0x80)
    v = Math.floor(v / 128)
  }
  out.push(v)
}

function tag(out: number[], field: number, wire: number) {
  varint(out, field * 8 + wire)
}

function uint(out: number[], field: number, value: number) {
  if (value === 0) return
  tag(out, field, 0)
  varint(out, value)
}

function bytes(out: number[], field: number, value: Uint8Array | number[]) {
  if (value.length === 0) return
  tag(out, field, 2)
  varint(out, value.length)
  for (const byte of value) out.push(byte)
}

function message(out: number[], field: number, value: number[]) {
  tag(out, field, 2)
  varint(out, value.length)
  out.push(...value)
}

const text = (out: number[], field: number, value: string) => {
  bytes(out, field, new TextEncoder().encode(value))
}

function float(out: number[], field: number, value: number) {
  if (value === 0) return
  tag(out, field, 5)
  const buffer = new DataView(new ArrayBuffer(4))
  buffer.setFloat32(0, value, true)
  for (let i = 0; i < 4; i += 1) out.push(buffer.getUint8(i))
}

function record(r: ReplayRecord): number[] {
  const out: number[] = []
  uint(out, 1, r.tMs)
  const body: number[] = []
  switch (r.kind) {
    case "frame":
      bytes(body, 1, r.image)
      uint(body, 2, r.format)
      uint(body, 3, r.widthPx)
      uint(body, 4, r.heightPx)
      float(body, 5, r.pxPerDp)
      message(out, 2, body)
      break
    case "touch":
      uint(body, 1, r.phase)
      float(body, 2, r.xDp)
      float(body, 3, r.yDp)
      uint(body, 4, r.pointerId)
      message(out, 3, body)
      break
    case "screen":
      text(body, 1, r.name)
      uint(body, 2, r.seq)
      message(out, 4, body)
      break
    case "event":
      text(body, 1, r.eventId)
      text(body, 2, r.name)
      text(body, 3, r.type)
      message(out, 5, body)
      break
    case "viewport":
      float(body, 1, r.widthDp)
      float(body, 2, r.heightDp)
      uint(body, 3, r.orientation)
      message(out, 6, body)
      break
    case "unknown":
      break
  }
  return out
}

export function encodeReplayChunk(chunk: ReplayChunk): Uint8Array {
  const out: number[] = []
  uint(out, 1, chunk.schemaVersion)
  text(out, 2, chunk.sessionId)
  text(out, 3, chunk.anonymousId)
  text(out, 4, chunk.userId)
  uint(out, 5, chunk.chunkIndex)
  uint(out, 6, chunk.startedAtMs)
  uint(out, 7, chunk.endedAtMs)
  const context: number[] = []
  const c = chunk.context
  ;[
    c.appVersion,
    c.appBuild,
    c.osName,
    c.osVersion,
    c.deviceModel,
    c.sdkName,
    c.sdkVersion,
  ].forEach((value, index) => {
    text(context, index + 1, value)
  })
  message(out, 8, context)
  for (const r of chunk.records) message(out, 9, record(r))
  return new Uint8Array(out)
}
