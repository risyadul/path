import { playerChunks, T0 } from "@/test/replay-fixtures"
import { describe, expect, it } from "vitest"
import {
  activeSpans,
  buildTimeline,
  chunkIndexAt,
  chunkWindow,
  formatPlayhead,
  frameAt,
  screenAt,
  skipIdle,
  touchesNear,
  viewportAt,
} from "./timeline"

describe("replay timeline", () => {
  const timeline = buildTimeline([...playerChunks].reverse())

  it("merges chunks in time order", () => {
    expect(timeline.startMs).toBe(T0)
    expect(timeline.endMs).toBe(T0 + 30_000)
    expect(timeline.screens.map((s) => s.name)).toEqual(["Home", "Payment"])
    expect(timeline.frames).toHaveLength(2)
  })

  it("finds what is showing at a time", () => {
    expect(frameAt(timeline, T0)).toBeUndefined()
    expect(frameAt(timeline, T0 + 5000)?.secure).toBe(false)
    expect(frameAt(timeline, T0 + 24_000)?.secure).toBe(true)
    expect(screenAt(timeline, T0 + 24_000)?.name).toBe("Payment")
    expect(viewportAt(timeline, T0 - 1)?.widthDp).toBe(360)
  })

  it("keeps touches visible briefly", () => {
    expect(
      touchesNear(timeline, T0 + 2100).map(({ touch }) => touch.phase),
    ).toEqual([3, 1])
    expect(touchesNear(timeline, T0 + 2700)).toEqual([])
  })

  it("skips idle stretches with a second of context", () => {
    // Last touch 2.08 s, next screen 23 s; last touch 25 s, end 30 s.
    expect(timeline.idle).toEqual([
      { from: T0 + 3080, to: T0 + 22_000 },
      { from: T0 + 26_000, to: T0 + 29_000 },
    ])
    expect(skipIdle(timeline.idle, T0 + 10_000)).toBe(T0 + 22_000)
    expect(skipIdle(timeline.idle, T0 + 1000)).toBe(T0 + 1000)
    expect(activeSpans(timeline)).toEqual([
      { from: T0, to: T0 + 3080 },
      { from: T0 + 22_000, to: T0 + 26_000 },
      { from: T0 + 29_000, to: T0 + 30_000 },
    ])
  })

  it("treats stretches of unloaded chunks as active", () => {
    // Chunk 1 (23–30 s) is not loaded: only chunk 0 is decoded.
    const partial = buildTimeline(
      [playerChunks[0]].filter((chunk) => chunk !== undefined),
      { startMs: T0, endMs: T0 + 30_000 },
      [{ from: T0 + 23_000, to: T0 + 30_000 }],
    )
    expect(partial.idle).toEqual([{ from: T0 + 3080, to: T0 + 22_000 }])
  })

  it("finds the chunk under the playhead and the window around it", () => {
    const spans = [0, 10, 20, 30].map((s) => ({
      startMs: T0 + s * 1000,
      endMs: T0 + s * 1000 + 9000,
    }))
    expect(chunkIndexAt(spans, T0 - 5)).toBe(0)
    expect(chunkIndexAt(spans, T0 + 9500)).toBe(0)
    expect(chunkIndexAt(spans, T0 + 10_000)).toBe(1)
    expect(chunkIndexAt(spans, T0 + 99_000)).toBe(3)
    expect(chunkIndexAt([], T0)).toBe(0)
    // Three chunks either side, plus the next one prefetched.
    expect(chunkWindow(0, 100)).toEqual({ from: 0, to: 4 })
    expect(chunkWindow(50, 100)).toEqual({ from: 47, to: 54 })
    expect(chunkWindow(99, 100)).toEqual({ from: 96, to: 99 })
    expect(chunkWindow(0, 0)).toEqual({ from: 0, to: -1 })
  })

  it("formats the playhead", () => {
    expect(formatPlayhead(0)).toBe("0:00")
    expect(formatPlayhead(83_400)).toBe("1:23")
    expect(formatPlayhead(3_723_000)).toBe("1:02:03")
  })
})
