import { encodeReplayChunk } from "@/test/replay-encode"
import { describe, expect, it } from "vitest"
import { decodeReplayChunk, ReplayDecodeError } from "./decode"

// The same bytes as server/internal/replaywire's golden chunk, which match the
// Android ProtoWriter byte for byte.
const GOLDEN_HEX =
  "0801122430313962633436302d643030312d373030302d383030302d3030303030303030303030311a2430313962633436302d643030322d373030302d383030302d3030303030303030303030322803308098a3e7ac3338e89fa3e7ac3342150a05312e322e30320c706174682d616e64726f69644a13088098a3e7ac33320a0d0000b44315000048444a11088098a3e7ac3322080a04486f6d6510014a1908e498a3e7ac3312100a035249461001180220032d000000404a1008c899a3e7ac331a07080115000028414a0908ac9aa3e7ac3312004a1c08e89fa3e7ac332a131204247461701a0b6175746f63617074757265"

const fromHex = (hex: string) =>
  new Uint8Array(hex.match(/../g)?.map((pair) => parseInt(pair, 16)) ?? [])

const t0 = 1764374400000

describe("decodeReplayChunk", () => {
  it("decodes the golden chunk from the Go decoder tests", () => {
    const chunk = decodeReplayChunk(fromHex(GOLDEN_HEX))
    expect(chunk.sessionId).toBe("019bc460-d001-7000-8000-000000000001")
    expect(chunk.anonymousId).toBe("019bc460-d002-7000-8000-000000000002")
    expect(chunk.chunkIndex).toBe(3)
    expect(chunk.startedAtMs).toBe(t0)
    expect(chunk.endedAtMs).toBe(t0 + 1000)
    expect(chunk.context.appVersion).toBe("1.2.0")
    expect(chunk.context.sdkName).toBe("path-android")
    expect(chunk.records.map((r) => r.kind)).toEqual([
      "viewport",
      "screen",
      "frame",
      "touch",
      "frame",
      "event",
    ])
    const [viewport, screen, frame, touch, secure, event] = chunk.records
    expect(viewport).toMatchObject({ widthDp: 360, heightDp: 800 })
    expect(screen).toMatchObject({ name: "Home", seq: 1 })
    expect(frame).toMatchObject({
      tMs: t0 + 100,
      format: 1,
      widthPx: 2,
      heightPx: 3,
      pxPerDp: 2,
      secure: false,
    })
    expect(frame?.kind === "frame" && Array.from(frame.image)).toEqual([
      0x52, 0x49, 0x46,
    ])
    expect(touch).toMatchObject({ tMs: t0 + 200, phase: 1, xDp: 10.5 })
    expect(secure).toMatchObject({ kind: "frame", secure: true })
    expect(event).toMatchObject({ name: "$tap", type: "autocapture" })
  })

  it("round-trips the test encoder", () => {
    const golden = fromHex(GOLDEN_HEX)
    expect(Array.from(encodeReplayChunk(decodeReplayChunk(golden)))).toEqual(
      Array.from(golden),
    )
  })

  it("skips unknown fields and keeps unknown record kinds as placeholders", () => {
    const golden = fromHex(GOLDEN_HEX)
    // field 15 varint 7, then a record with only an unknown oneof member (field 9).
    const extra = [0x78, 0x07, 0x4a, 0x04, 0x4a, 0x02, 0x08, 0x01]
    const chunk = decodeReplayChunk(new Uint8Array([...golden, ...extra]))
    expect(chunk.records).toHaveLength(7)
    expect(chunk.records[6]).toEqual({ kind: "unknown", tMs: 0 })
  })

  it("rejects malformed input", () => {
    const golden = fromHex(GOLDEN_HEX)
    const cases = [
      golden.subarray(0, golden.length - 3),
      new Uint8Array([0x12, 0x09, 0x01]),
      new Uint8Array([0x08, 0x02]),
      new Uint8Array([0x0b]),
      new Uint8Array([
        0x08, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01,
      ]),
      new Uint8Array([0x08, 0x01, 0x12, 0x02, 0xc3, 0x28]),
    ]
    for (const bytes of cases) {
      expect(() => decodeReplayChunk(bytes)).toThrow(ReplayDecodeError)
    }
  })

  it("never throws anything but ReplayDecodeError on random input", () => {
    let seed = 7
    const random = () => {
      seed = (seed * 1103515245 + 12345) % 2 ** 31
      return seed / 2 ** 31
    }
    const golden = fromHex(GOLDEN_HEX)
    for (let i = 0; i < 2000; i += 1) {
      const bytes = golden.slice()
      for (let flips = 0; flips < 3; flips += 1) {
        bytes[Math.floor(random() * bytes.length)] = Math.floor(random() * 256)
      }
      try {
        decodeReplayChunk(bytes)
      } catch (error) {
        expect(error).toBeInstanceOf(ReplayDecodeError)
      }
    }
  })
})
