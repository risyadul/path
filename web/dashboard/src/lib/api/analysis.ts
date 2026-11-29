import * as z from "zod/mini"
import { apiRequest, projectPath } from "./index"
import { parseEach } from "./schemas"

/*
 * Analysis endpoints (docs: M2 dashboard API contract): pickers, Insights,
 * Funnels and Retention. Requests are built by the screens from URL state;
 * responses are validated loosely so new fields never break the dashboard.
 */

export const FILTER_OPS = [
  "eq",
  "neq",
  "contains",
  "not_contains",
  "set",
  "not_set",
] as const
export type FilterOp = (typeof FILTER_OPS)[number]

export const PROPERTY_KINDS = ["property", "context"] as const
export type PropertyKind = (typeof PROPERTY_KINDS)[number]

export type PropertyRef = { kind: PropertyKind; key: string }

export type Filter = PropertyRef & { op: FilterOp; value?: string }

/** A stored event name or a defined event, as the query API takes them. */
export type ApiEventRef = { event: string } | { defined_event_id: string }

export type Granularity = "hour" | "day" | "week"
export type Measure = "total" | "uniques" | "per_user"

export type InsightsRequest = {
  date_from: string
  date_to: string
  granularity: Granularity
  series: (ApiEventRef & { measure: Measure; filters: Filter[] })[]
  breakdown: PropertyRef | null
  filters: Filter[]
  compare: boolean
}

export type FunnelRequest = {
  date_from: string
  date_to: string
  steps: (ApiEventRef & { filters: Filter[] })[]
  window_seconds: number
  breakdown: PropertyRef | null
  filters: Filter[]
}

export type RetentionRequest = {
  date_from: string
  date_to: string
  start_event: string | { defined_event_id: string }
  return_event: string | { defined_event_id: string }
  period: "day" | "week"
  periods: number
  filters: Filter[]
}

function postJson<T>(
  path: `/${string}`,
  body: unknown,
  decode: (body: unknown) => T,
  signal?: AbortSignal,
): Promise<T> {
  return apiRequest(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
    signal,
    decode,
    timeoutMs: 60_000,
  })
}

/* Pickers */

const eventNameSchema = z.looseObject({
  event: z.string(),
  type: z.optional(z.nullable(z.string())),
  /** "defined" for defined events; older servers omit it. */
  kind: z.optional(z.string()),
  defined_event_id: z.optional(z.string()),
  count_30d: z.optional(z.nullable(z.number())),
  last_seen: z.optional(z.nullable(z.string())),
})
export type EventName = z.infer<typeof eventNameSchema>

const eventNamesSchema = z.looseObject({ names: z.array(eventNameSchema) })

export function fetchEventNames(
  projectId: string,
  {
    search,
    signal,
    kind,
    limit = 50,
  }: {
    search: string
    signal?: AbortSignal
    kind?: "event" | "defined"
    limit?: number
  },
): Promise<EventName[]> {
  const params = new URLSearchParams({ search, limit: String(limit) })
  if (kind) params.set("kind", kind)
  return apiRequest(`${projectPath(projectId)}/event-names?${params}`, {
    signal,
    decode: (body) => eventNamesSchema.parse(body).names,
  })
}

const propertyKeySchema = z.looseObject({
  key: z.string(),
  kind: z.enum(PROPERTY_KINDS),
})
export type PropertyKey = z.infer<typeof propertyKeySchema>

const propertyKeysSchema = z.looseObject({
  keys: z.array(z.unknown()),
})

export function fetchPropertyKeys(
  projectId: string,
  { event, signal }: { event?: string; signal?: AbortSignal },
): Promise<PropertyKey[]> {
  const params = new URLSearchParams()
  if (event) params.set("event", event)
  const query = params.size > 0 ? `?${params}` : ""
  return apiRequest(`${projectPath(projectId)}/property-keys${query}`, {
    signal,
    decode: (body) =>
      parseEach(propertyKeySchema, propertyKeysSchema.parse(body).keys),
  })
}

/* Insights */

const pointSchema = z.looseObject({ t: z.string(), v: z.number() })

/**
 * A breakdown key: `breakdown_value` is null for events without the key and
 * on the one `is_other` series/row that holds every value outside the top ten.
 */
const breakdownKeyShape = {
  breakdown_value: z.optional(z.nullable(z.string())),
  is_other: z.optional(z.boolean()),
}

const insightsSeriesSchema = z.looseObject({
  /** Index of the requested series this answers (absent from older servers). */
  series_index: z.optional(z.number()),
  label: z.string(),
  event: z.string(),
  defined_event_id: z.optional(z.string()),
  measure: z.string(),
  ...breakdownKeyShape,
  total: z.number(),
  points: z.array(pointSchema),
})
export type InsightsSeries = z.infer<typeof insightsSeriesSchema>

const insightsResultSchema = z.looseObject({
  series: z.array(insightsSeriesSchema),
  compare: z.optional(z.nullable(z.array(insightsSeriesSchema))),
})
export type InsightsResult = z.infer<typeof insightsResultSchema>

export function fetchInsights(
  projectId: string,
  request: InsightsRequest,
  signal?: AbortSignal,
): Promise<InsightsResult> {
  return postJson(
    `${projectPath(projectId)}/insights`,
    request,
    (body) => insightsResultSchema.parse(body),
    signal,
  )
}

/* Funnels */

const funnelStepSchema = z.looseObject({
  event: z.string(),
  count: z.number(),
  conversion_from_first: z.number(),
  conversion_from_previous: z.number(),
  median_seconds_from_previous: z.optional(z.nullable(z.number())),
})
export type FunnelStep = z.infer<typeof funnelStepSchema>

const funnelResultSchema = z.looseObject({
  steps: z.array(funnelStepSchema),
  breakdowns: z.optional(
    z.nullable(
      z.array(
        z.looseObject({
          value: z.nullable(z.string()),
          is_other: z.optional(z.boolean()),
          steps: z.array(funnelStepSchema),
        }),
      ),
    ),
  ),
})
export type FunnelResult = z.infer<typeof funnelResultSchema>

export function fetchFunnel(
  projectId: string,
  request: FunnelRequest,
  signal?: AbortSignal,
): Promise<FunnelResult> {
  return postJson(
    `${projectPath(projectId)}/funnels`,
    request,
    (body) => funnelResultSchema.parse(body),
    signal,
  )
}

/* Retention */

const cohortSchema = z.looseObject({
  start: z.string(),
  size: z.number(),
  values: z.array(z.number()),
})
export type Cohort = z.infer<typeof cohortSchema>

const retentionResultSchema = z.looseObject({ cohorts: z.array(cohortSchema) })
export type RetentionResult = z.infer<typeof retentionResultSchema>

export function fetchRetention(
  projectId: string,
  request: RetentionRequest,
  signal?: AbortSignal,
): Promise<RetentionResult> {
  return postJson(
    `${projectPath(projectId)}/retention`,
    request,
    (body) => retentionResultSchema.parse(body),
    signal,
  )
}
