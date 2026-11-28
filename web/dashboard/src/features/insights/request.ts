import type { InsightsRequest } from "@/lib/api/analysis"
import { refBody } from "../pickers/event-ref"
import { effectiveGranularity, resolveRange } from "../query/date-range"
import type { InsightsSearch } from "./insights-search"

/** The Insights API body for the URL state, or `null` until a series has an event. */
export function buildInsightsRequest(
  search: InsightsSearch,
  today: string,
): InsightsRequest | null {
  const series = search.series ?? []
  if (series.length === 0) return null
  const range = resolveRange(search, today)
  return {
    date_from: range.from,
    date_to: range.to,
    granularity: effectiveGranularity(search, range),
    series: series.map((item) => ({
      ...refBody(item),
      measure: item.measure,
      filters: item.filters ?? [],
    })),
    breakdown: search.breakdown ?? null,
    filters: search.filters ?? [],
    compare: search.compare === true,
  }
}
