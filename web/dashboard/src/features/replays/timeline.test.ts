import { playerChunks, T0 } from "@/test/replay-fixtures"
import { describe, expect, it } from "vitest"
import {
  activeSpans,
  buildTimeline,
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

  it("formats the playhead", () => {
    expect(formatPlayhead(0)).toBe("0:00")
    expect(formatPlayhead(83_400)).toBe("1:23")
    expect(formatPlayhead(3_723_000)).toBe("1:02:03")
  })
})
