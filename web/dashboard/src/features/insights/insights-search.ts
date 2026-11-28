import type { Filter, Measure, PropertyRef } from "@/lib/api/analysis"
import * as z from "zod/mini"
import {
  listOf,
  MAX_FILTERS,
  nameSchema,
  normalizeShared,
  optionalRef,
  sharedQueryShape,
  filterSchema,
  type SharedQuery,
} from "../query/query-search"

export const MAX_SERIES = 5
export const MEASURES = ["total", "uniques", "per_user"] as const
export const CHART_TYPES = ["line", "bar"] as const
export type ChartType = (typeof CHART_TYPES)[number]

export type SeriesQuery = {
  event: string
  measure: Measure
  filters?: Filter[]
}

const seriesSchema = z.pipe(
  z.object({
    event: nameSchema,
    measure: z.catch(z.optional(z.enum(MEASURES)), undefined),
    filters: listOf(filterSchema, MAX_FILTERS),
  }),
  z.transform(({ event, measure, filters }): SeriesQuery =>
    filters
      ? { event, measure: measure ?? "total", filters }
      : { event, measure: measure ?? "total" },
  ),
)

export type InsightsSearch = SharedQuery & {
  series?: SeriesQuery[]
  breakdown?: PropertyRef
  chart?: ChartType
}

const schema = z.object({
  ...sharedQueryShape,
  series: listOf(seriesSchema, MAX_SERIES),
  breakdown: optionalRef,
  chart: z.catch(z.optional(z.enum(CHART_TYPES)), undefined),
})

/**
 * `/insights?series=[{"event":"Order Created","measure":"uniques"}]&range=7d&chart=bar`
 */
export function validateInsightsSearch(
  search: Record<string, unknown>,
): InsightsSearch {
  const parsed = normalizeShared(schema.parse(search))
  return {
    ...parsed,
    chart: parsed.chart === "line" ? undefined : parsed.chart,
  }
}
