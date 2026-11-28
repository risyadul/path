import { describe, expect, it } from "vitest"
import {
  effectiveGranularity,
  formatRange,
  presetRange,
  previousPeriod,
  rangeDays,
  resolveRange,
  todayUtc,
} from "./date-range"

const today = "2026-11-29"

describe("date ranges", () => {
  it.each([
    ["today", "2026-11-29", "2026-11-29"],
    ["yesterday", "2026-11-28", "2026-11-28"],
    ["7d", "2026-11-23", "2026-11-29"],
    ["30d", "2026-10-31", "2026-11-29"],
    ["3m", "2026-08-30", "2026-11-29"],
    ["6m", "2026-05-30", "2026-11-29"],
    ["12m", "2025-11-30", "2026-11-29"],
  ] as const)("resolves %s to an inclusive range", (preset, from, to) => {
    expect(presetRange(preset, today)).toEqual({ from, to })
  })

  it("clamps month arithmetic to the end of shorter months", () => {
    expect(presetRange("3m", "2026-05-31")).toEqual({
      from: "2026-03-01",
      to: "2026-05-31",
    })
  })

  it("uses the custom range when both dates are present, else the default preset", () => {
    expect(
      resolveRange(
        { from: "2026-11-01", to: "2026-11-02", range: "7d" },
        today,
      ),
    ).toEqual({
      from: "2026-11-01",
      to: "2026-11-02",
    })
    expect(resolveRange({}, today)).toEqual({ from: "2026-10-31", to: today })
  })

  it("compares with the period of equal length just before", () => {
    const range = { from: "2026-11-23", to: "2026-11-29" }
    expect(rangeDays(range)).toBe(7)
    expect(previousPeriod(range)).toEqual({
      from: "2026-11-16",
      to: "2026-11-22",
    })
  })

  it("only queries hourly points on short ranges", () => {
    expect(
      effectiveGranularity(
        { granularity: "hour", range: "7d" },
        presetRange("7d", today),
      ),
    ).toBe("hour")
    expect(
      effectiveGranularity({ granularity: "hour" }, presetRange("30d", today)),
    ).toBe("day")
    expect(effectiveGranularity({}, presetRange("30d", today))).toBe("day")
  })

  it("formats ranges for people", () => {
    expect(formatRange({ from: "2026-11-01", to: "2026-11-29" })).toBe(
      "Nov 1 – Nov 29, 2026",
    )
    expect(formatRange({ from: "2025-12-30", to: "2026-01-02" })).toBe(
      "Dec 30, 2025 – Jan 2, 2026",
    )
    expect(formatRange({ from: today, to: today })).toBe("Nov 29, 2026")
    expect(todayUtc(new Date("2026-11-29T23:59:59Z"))).toBe(today)
  })
})
