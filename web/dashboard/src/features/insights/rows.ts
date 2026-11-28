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

/** Breakdown value the API uses for everything outside the top values. */
export const OTHER_VALUE = "$other"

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
  previous: {
    total: number
    points: readonly { t: string; v: number }[]
  } | null
}

export function breakdownLabel(value: string | null | undefined): string {
  if (value === OTHER_VALUE) return "Other values"
  if (value === null || value === undefined || value === "") return "(not set)"
  return value
}

const measureLabel = (measure: string) =>
  (MEASURE_LABELS as Partial<Record<string, string>>)[measure] ?? measure

/**
 * Turns the API series into display rows: each gets the letter of the
 * series it answers (A–E), a colour slot and its previous-period twin.
 */
export function buildRows(
  result: InsightsResult,
  requested: readonly SeriesQuery[],
  hasBreakdown: boolean,
): InsightsRow[] {
  let pointer = 0
  const letterOf = (series: InsightsSeries) => {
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

  const compare = result.compare ?? null
  const occurrences = new Map<string, number>()
  const identity = (series: InsightsSeries) =>
    `${series.event}\u0000${series.measure}\u0000${series.breakdown_value ?? ""}`
  const previousByKey = new Map<string, InsightsSeries>()
  if (compare) {
    const seen = new Map<string, number>()
    for (const series of compare) {
      const base = identity(series)
      const count = seen.get(base) ?? 0
      seen.set(base, count + 1)
      previousByKey.set(`${base}\u0000${String(count)}`, series)
    }
  }

  return result.series.map((series, index) => {
    const base = identity(series)
    const count = occurrences.get(base) ?? 0
    occurrences.set(base, count + 1)
    const key = `${base}\u0000${String(count)}`
    const letter = letterOf(series)
    const breakdown = hasBreakdown
      ? breakdownLabel(series.breakdown_value)
      : null
    const previous = compare
      ? (previousByKey.get(key) ?? compare[index])
      : undefined
    return {
      key: `${letter}\u0000${key}`,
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
