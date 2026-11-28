import type { Filter, PropertyRef } from "@/lib/api/analysis"
import * as z from "zod/mini"
import {
  filterSchema,
  listOf,
  MAX_FILTERS,
  nameSchema,
  normalizeShared,
  optionalRef,
  sharedQueryShape,
  type SharedQuery,
} from "../query/query-search"

export const MIN_STEPS = 2
export const MAX_STEPS = 10
export const DEFAULT_WINDOW_SECONDS = 86_400
export const MIN_WINDOW_SECONDS = 60
export const MAX_WINDOW_SECONDS = 90 * 86_400

export type StepQuery = { event: string; filters?: Filter[] }

const stepSchema = z.pipe(
  z.object({ event: nameSchema, filters: listOf(filterSchema, MAX_FILTERS) }),
  z.transform(({ event, filters }): StepQuery =>
    filters ? { event, filters } : { event },
  ),
)

export type FunnelsSearch = SharedQuery & {
  steps?: StepQuery[]
  window?: number
  breakdown?: PropertyRef
}

const schema = z.object({
  ...sharedQueryShape,
  steps: listOf(stepSchema, MAX_STEPS),
  window: z.catch(
    z.optional(
      z.int().check(z.gte(MIN_WINDOW_SECONDS), z.lte(MAX_WINDOW_SECONDS)),
    ),
    undefined,
  ),
  breakdown: optionalRef,
})

/** `/funnels?steps=[{"event":"Cart Viewed"},{"event":"Order Created"}]&window=3600` */
export function validateFunnelsSearch(
  search: Record<string, unknown>,
): FunnelsSearch {
  const parsed = normalizeShared(schema.parse(search))
  // Funnels have no time series: granularity and compare do not apply.
  return {
    ...parsed,
    granularity: undefined,
    compare: undefined,
    window:
      parsed.window === DEFAULT_WINDOW_SECONDS ? undefined : parsed.window,
  }
}
