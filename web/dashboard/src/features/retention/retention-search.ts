import * as z from "zod/mini"
import { definedIdSchema, type EventRef } from "../pickers/event-ref"
import {
  nameSchema,
  normalizeShared,
  sharedQueryShape,
  type SharedQuery,
} from "../query/query-search"

export const RETENTION_PERIODS = ["day", "week"] as const
export type RetentionPeriod = (typeof RETENTION_PERIODS)[number]

/** Columns offered per bucket size; the first is the default. */
export const PERIOD_COUNTS: Record<RetentionPeriod, readonly number[]> = {
  day: [8, 15, 31],
  week: [8, 13, 26],
}
export const MAX_PERIODS = 31

/** A retention event in the URL: a stored name, or `{"defined":"<uuid>"}`. */
export type RetentionEvent = string | { defined: string }

export type RetentionSearch = SharedQuery & {
  start?: RetentionEvent
  return?: RetentionEvent
  period?: RetentionPeriod
  periods?: number
}

const optionalName = z.catch(
  z.optional(
    z.union([
      nameSchema,
      z.pipe(
        z.object({ defined: definedIdSchema }),
        z.transform(({ defined }) => ({ defined: defined.toLowerCase() })),
      ),
    ]),
  ),
  undefined,
)

export const retentionRef = (value: RetentionEvent): EventRef =>
  typeof value === "string" ? { event: value } : value

export const retentionValue = (ref: EventRef): RetentionEvent =>
  "defined" in ref ? { defined: ref.defined } : ref.event

const schema = z.object({
  ...sharedQueryShape,
  start: optionalName,
  return: optionalName,
  period: z.catch(z.optional(z.enum(RETENTION_PERIODS)), undefined),
  periods: z.catch(
    z.optional(z.int().check(z.gte(1), z.lte(MAX_PERIODS))),
    undefined,
  ),
})

/** `/retention?start=Signed%20Up&return=Order%20Created&period=week` */
export function validateRetentionSearch(
  search: Record<string, unknown>,
): RetentionSearch {
  const parsed = normalizeShared(schema.parse(search))
  const period = parsed.period ?? "day"
  return {
    ...parsed,
    granularity: undefined,
    compare: undefined,
    period: period === "day" ? undefined : period,
    periods:
      parsed.periods === PERIOD_COUNTS[period][0] ? undefined : parsed.periods,
  }
}

export function periodsOf(search: RetentionSearch): number {
  return search.periods ?? PERIOD_COUNTS[search.period ?? "day"][0] ?? 8
}
