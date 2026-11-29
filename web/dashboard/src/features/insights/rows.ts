import type {
  InsightsResult,
  InsightsSeries,
  Measure,
} from "@/lib/api/analysis"
import type { SeriesQuery } from "./insights-search"

export const SERIES_LETTERS = ["A", "B", "C", "D", "E"] as const

export const MEASURE_LABELS: Record<Measure, string> = {
  total: "Total events",
  uniques: "Unique users",
  per_user: "Average per user",
}

export type InsightsRow = {
  key: string
  letter: string
  event: string
  measure: string
  breakdown: string | null
  /** "Order Created · Unique users · Android" */
  name: string
  total: number
  points: readonly { t: string; v: number }[]
  colorIndex: number
  /** The previous period's series with the same key; null when it had none. */
  previous: {
    total: number
    points: readonly { t: string; v: number }[]
  } | null
}

/** A breakdown key as the API sends it on series and funnel rows. */
export type BreakdownKey = {
  breakdown_value?: string | null
  is_other?: boolean
}

/** Human label for a breakdown key. Values are shown verbatim, whatever they look like. */
export function breakdownLabel({ breakdown_value, is_other }: BreakdownKey) {
  if (is_other === true) return "Other values"
  if (breakdown_value === null || breakdown_value === undefined) {
    return "(not set)"
  }
  return breakdown_value
}

const measureLabel = (measure: string) =>
  (MEASURE_LABELS as Partial<Record<string, string>>)[measure] ?? measure

/**
 * Turns the API series into display rows: each gets the letter of the
 * series it answers (A–E), a colour slot and its previous-period twin,
 * matched by key. A row whose key the previous period lacks gets none.
 */
export function buildRows(
  result: InsightsResult,
  requested: readonly SeriesQuery[],
  hasBreakdown: boolean,
): InsightsRow[] {
  let pointer = 0
  // Older servers send no series_index: match event and measure in order.
  const letterOf = (series: InsightsSeries) => {
    if (series.series_index !== undefined) {
      return SERIES_LETTERS[series.series_index] ?? "?"
    }
    for (let index = pointer; index < requested.length; index += 1) {
      const candidate = requested[index]
      const sameEvent =
        candidate !== undefined &&
        ("defined" in candidate
          ? candidate.defined === series.defined_event_id
          : series.defined_event_id === undefined &&
            candidate.event === series.event)
      if (sameEvent && candidate.measure === series.measure) {
        pointer = index
        return SERIES_LETTERS[index] ?? "?"
      }
    }
    return SERIES_LETTERS[pointer] ?? "?"
  }

  const identity = (series: InsightsSeries) =>
    JSON.stringify([
      series.series_index ?? null,
      series.event,
      series.measure,
      series.breakdown_value ?? null,
      series.is_other === true,
    ])
  /** identity + occurrence, so repeated identical series stay apart. */
  const keysOf = (list: readonly InsightsSeries[]) => {
    const seen = new Map<string, number>()
    return list.map((series) => {
      const base = identity(series)
      const count = seen.get(base) ?? 0
      seen.set(base, count + 1)
      return `${base}#${String(count)}`
    })
  }

  const compare = result.compare ?? null
  const previousByKey = new Map<string, InsightsSeries>()
  if (compare) {
    keysOf(compare).forEach((key, index) => {
      const series = compare[index]
      if (series) previousByKey.set(key, series)
    })
  }

  const keys = keysOf(result.series)
  return result.series.map((series, index) => {
    const key = keys[index] ?? String(index)
    const letter = letterOf(series)
    const breakdown = hasBreakdown ? breakdownLabel(series) : null
    const previous = previousByKey.get(key)
    return {
      key: `${letter}:${key}`,
      letter,
      event: series.event,
      measure: series.measure,
      breakdown,
      name: [series.event, measureLabel(series.measure), breakdown]
        .filter((part) => part !== null)
        .join(" · "),
      total: series.total,
      points: series.points,
      colorIndex: index,
      previous: previous
        ? { total: previous.total, points: previous.points }
        : null,
    }
  })
}
