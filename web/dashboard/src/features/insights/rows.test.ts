import type { InsightsResult, InsightsSeries } from "@/lib/api/analysis"
import { points } from "@/test/fixtures"
import { describe, expect, it } from "vitest"
import { buildRows } from "./rows"

const requested = [
  { event: "Order Created", measure: "total" },
  { event: "Order Created", measure: "total" },
] as const

const series = (
  index: number,
  value: string | null,
  total: number,
  extra: Partial<InsightsSeries> = {},
): InsightsSeries => ({
  series_index: index,
  label: "x",
  event: "Order Created",
  measure: "total",
  breakdown_value: value,
  total,
  points: points([total]),
  ...extra,
})

describe("Insights rows", () => {
  it("pairs previous-period series by key and leaves unmatched rows without one", () => {
    const result: InsightsResult = {
      series: [
        series(0, "pro", 5),
        series(0, null, 4),
        series(0, null, 3, { is_other: true }),
        series(1, "pro", 2),
      ],
      // The previous period lacks A·pro and A·(not set); a positional fallback
      // would pair A·pro with B·pro's previous value.
      compare: [series(0, null, 7, { is_other: true }), series(1, "pro", 9)],
    }
    const rows = buildRows(result, requested, true)
    expect(
      rows.map(({ letter, breakdown, previous }) => [
        letter,
        breakdown,
        previous?.total ?? null,
      ]),
    ).toEqual([
      ["A", "pro", null],
      ["A", "(not set)", null],
      ["A", "Other values", 7],
      ["B", "pro", 9],
    ])
    expect(new Set(rows.map(({ key }) => key)).size).toBe(rows.length)
  })

  it("keeps an empty comparison distinct from no comparison", () => {
    const rows = buildRows(
      { series: [series(0, null, 1)], compare: [] },
      requested,
      false,
    )
    expect(rows[0]?.previous).toBeNull()
  })
})
