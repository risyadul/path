import {
  FILTER_OPS,
  PROPERTY_KINDS,
  type Filter,
  type Granularity,
  type PropertyRef,
} from "@/lib/api/analysis"
import * as z from "zod/mini"

/*
 * URL state shared by Insights, Funnels and Retention. Everything a query
 * needs lives in the search params so a link reproduces the view exactly.
 * Defaults are left out of the URL; invalid values fall back to them instead
 * of failing the page, so an old or hand-edited link still opens.
 */

export const RANGE_PRESETS = [
  "today",
  "yesterday",
  "7d",
  "30d",
  "3m",
  "6m",
  "12m",
] as const
export type RangePreset = (typeof RANGE_PRESETS)[number]
export const DEFAULT_RANGE: RangePreset = "30d"

export const GRANULARITIES = ["hour", "day", "week"] as const
export const DEFAULT_GRANULARITY: Granularity = "day"

export const MAX_FILTERS = 20
/** The API's limits: event names and property keys, and filter values. */
const MAX_NAME = 255
export const MAX_VALUE = 1024

/** A non-empty event name or property key the API accepts. */
export const nameSchema = z
  .string()
  .check(z.minLength(1), z.maxLength(MAX_NAME))

export const propertyRefSchema = z.object({
  kind: z.enum(PROPERTY_KINDS),
  key: nameSchema,
})

export const filterSchema = z.pipe(
  z.object({
    kind: z.enum(PROPERTY_KINDS),
    key: nameSchema,
    op: z.enum(FILTER_OPS),
    value: z.optional(z.string().check(z.maxLength(MAX_VALUE))),
  }),
  z.transform((filter): Filter => {
    const { kind, key, op } = filter
    return op === "set" || op === "not_set"
      ? { kind, key, op }
      : { kind, key, op, value: filter.value ?? "" }
  }),
)

/**
 * An array in the URL: keeps the valid items (up to `max`) and drops the
 * rest. An empty result becomes `undefined` so it disappears from the URL.
 */
export function listOf<T>(item: z.ZodMiniType<T>, max: number) {
  return z.optional(
    z.pipe(
      z.unknown(),
      z.transform((value): T[] | undefined => {
        if (!Array.isArray(value)) return undefined
        const items: T[] = []
        for (const candidate of value) {
          const result = item.safeParse(candidate)
          if (result.success) items.push(result.data)
          if (items.length === max) break
        }
        return items.length > 0 ? items : undefined
      }),
    ),
  )
}

export const optionalRef = z.catch(z.optional(propertyRefSchema), undefined)
const isoDate = z.catch(z.optional(z.iso.date()), undefined)

export const sharedQueryShape = {
  range: z.catch(z.optional(z.enum(RANGE_PRESETS)), undefined),
  from: isoDate,
  to: isoDate,
  granularity: z.catch(z.optional(z.enum(GRANULARITIES)), undefined),
  compare: z.catch(z.optional(z.boolean()), undefined),
  filters: listOf(filterSchema, MAX_FILTERS),
  /** The saved report this view was opened from. */
  report: z.catch(z.optional(nameSchema), undefined),
}

export type SharedQuery = {
  range?: RangePreset
  from?: string
  to?: string
  granularity?: Granularity
  compare?: boolean
  filters?: Filter[]
  report?: string
}

/**
 * A complete, ordered custom range wins over a preset; anything else drops
 * the custom dates. The default preset and default granularity are left out.
 */
export function normalizeShared<T extends SharedQuery>(search: T): T {
  const custom =
    search.from !== undefined &&
    search.to !== undefined &&
    search.from <= search.to
  return {
    ...search,
    range: custom || search.range === DEFAULT_RANGE ? undefined : search.range,
    from: custom ? search.from : undefined,
    to: custom ? search.to : undefined,
    granularity:
      search.granularity === DEFAULT_GRANULARITY
        ? undefined
        : search.granularity,
    compare: search.compare === true ? true : undefined,
  }
}

/** Keys that belong to the view, not the saved query. */
const VIEW_KEYS = new Set(["project", "report"])

/** The part of the search that a saved report stores. */
export function reportQueryOf(
  search: Record<string, unknown>,
): Record<string, unknown> {
  return Object.fromEntries(
    Object.entries(search).filter(
      ([key, value]) => !VIEW_KEYS.has(key) && value !== undefined,
    ),
  )
}

export const refEquals = (
  a: PropertyRef | null | undefined,
  b: PropertyRef | null | undefined,
) => a?.kind === b?.kind && a?.key === b?.key

/** The item without an empty `filters` list, so it stays out of the URL. */
export function dropEmptyFilters<T extends { filters?: Filter[] }>(item: T): T {
  if (item.filters === undefined || item.filters.length > 0) return item
  const rest = { ...item }
  delete rest.filters
  return rest
}
