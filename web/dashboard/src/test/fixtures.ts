import type { InsightsResult, InsightsSeries } from "@/lib/api/analysis"

/** Dense daily points over Nov 1–4, 2026. */
export function points(values: readonly number[], start = "2026-11-01") {
  return values.map((v, index) => ({
    t: new Date(
      Date.parse(`${start}T00:00:00Z`) + index * 86_400_000,
    ).toISOString(),
    v,
  }))
}

export const insightsResult: InsightsResult = {
  series: [
    {
      label: "Order Created",
      event: "Order Created",
      measure: "total",
      breakdown_value: null,
      total: 100,
      points: points([10, 20, 30, 40]),
    },
    {
      label: "Cart Viewed",
      event: "Cart Viewed",
      measure: "uniques",
      breakdown_value: null,
      total: 70,
      points: points([5, 15, 25, 25]),
    },
  ],
  compare: null,
}

const [orders, carts] = insightsResult.series as [
  InsightsSeries,
  InsightsSeries,
]

export const insightsWithCompare: InsightsResult = {
  ...insightsResult,
  compare: [
    {
      ...orders,
      total: 80,
      points: points([20, 20, 20, 20], "2026-10-28"),
    },
    {
      ...carts,
      total: 0,
      points: points([0, 0, 0, 0], "2026-10-28"),
    },
  ],
}
