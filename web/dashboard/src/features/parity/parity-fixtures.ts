import type { ParityDay, ParityEvent, ParityReport } from "@/lib/api/parity"

/** 14 days ending 2026-11-28; `pathFor` gives the Path count per day index. */
export function parityEvent(
  event: string,
  rank: number,
  source: number,
  pathFor: (index: number) => number,
  { days = 14, tolerance = 0.02 } = {},
): ParityEvent {
  const daily: ParityDay[] = Array.from({ length: days }, (_, index) => {
    const path = pathFor(index)
    const ratio = source === 0 ? null : (path - source) / source
    return {
      day: `2026-11-${String(15 + 14 - days + index).padStart(2, "0")}`,
      source_count: source,
      path_count: path,
      diff_ratio: ratio,
      within:
        ratio === null ? path === 0 : Math.abs(ratio) <= tolerance + 1e-12,
    }
  })
  const ratios = daily.flatMap((d) =>
    d.diff_ratio === null ? [] : [Math.abs(d.diff_ratio)],
  )
  const within = daily.filter((d) => d.within).length
  return {
    event,
    rank,
    source_total: source * days,
    path_total: daily.reduce((sum, d) => sum + d.path_count, 0),
    max_abs_diff_ratio: ratios.length ? Math.max(...ratios) : null,
    days_within: within,
    days_evaluated: days,
    within_tolerance: days === 14 && within === 14,
    daily,
  }
}

const base = {
  source: "mixpanel",
  required_days: 14,
  tolerance: 0.02,
  top_n: 50,
  window: { from: "2026-11-15", to: "2026-11-28" },
  last_computed_at: "2026-11-29T03:00:04.120Z",
  stale: false,
}

export const failingReport: ParityReport = {
  ...base,
  status: "fail",
  days_collected: 14,
  passing_streak_days: 3,
  events: [
    parityEvent("App Opened", 1, 2000, (i) => (i === 10 ? 2060 : 1990)),
    parityEvent("Order Created", 2, 1000, () => 1005),
    parityEvent("Voucher Applied", 3, 50, (i) => (i < 12 ? 50 : 51)),
  ],
  path_only: [{ event: "order_created", count: 168 }],
  source_only: [{ event: "Order Placed", count: 560 }],
}

export const passingReport: ParityReport = {
  ...base,
  status: "pass",
  days_collected: 14,
  passing_streak_days: 14,
  events: [
    parityEvent("App Opened", 1, 2000, () => 1995),
    parityEvent("Order Created", 2, 1000, () => 1000),
  ],
  path_only: [],
  source_only: [],
}

// The job stopped after five passing days: the API reports stale, not
// insufficient_data, once its newest row is more than 36 hours old.
export const collectingReport: ParityReport = {
  ...base,
  status: "stale",
  days_collected: 5,
  passing_streak_days: 5,
  stale: true,
  events: [parityEvent("App Opened", 1, 2000, () => 2000, { days: 5 })],
  path_only: [],
  source_only: [],
}

export const emptyReport: ParityReport = {
  ...base,
  status: "insufficient_data",
  days_collected: 0,
  passing_streak_days: 0,
  window: null,
  last_computed_at: null,
  events: [],
  path_only: [],
  source_only: [],
}
