import * as z from "zod/mini"

/*
 * Response schemas for the dashboard API (/api/v1). Objects are loose so the
 * API can add fields without breaking older dashboards; only the fields the
 * dashboard reads are required.
 */

export const EVENT_TYPES = [
  "track",
  "screen",
  "autocapture",
  "identify",
  "alias",
  "network_error",
] as const

export const eventTypeSchema = z.enum(EVENT_TYPES)
export type EventType = z.infer<typeof eventTypeSchema>

/*
 * Nullability follows spec/openapi/api.v1.yaml: the server sends null, never
 * "", for a value the SDK did not report (NullableString / NullableNumber).
 * Leaves are also optional so an older server that omits one still parses.
 */
const nullableString = z.optional(z.nullable(z.string()))
const nullableNumber = z.optional(z.nullable(z.number()))

const screenSchema = z.looseObject({
  name: nullableString,
  seq: nullableNumber,
  previous: nullableString,
})

const contextSchema = z.looseObject({
  app: z.looseObject({ version: nullableString, build: nullableString }),
  os: z.looseObject({ name: nullableString, version: nullableString }),
  device: z.looseObject({
    model: nullableString,
    manufacturer: nullableString,
  }),
  network: z.looseObject({ type: nullableString, carrier: nullableString }),
  locale: nullableString,
  sdk: z.looseObject({ name: nullableString, version: nullableString }),
})

const elementSchema = z.looseObject({
  selector: z.string(),
  path_id: nullableString,
  interaction: nullableString,
  target: z.looseObject({
    class: nullableString,
    res_id: nullableString,
    text: nullableString,
  }),
  x_dp: nullableNumber,
  y_dp: nullableNumber,
})

const networkSchema = z.looseObject({
  method: z.string(),
  path: z.string(),
  status: nullableNumber,
  duration_ms: nullableNumber,
})

export const eventSchema = z.looseObject({
  event_id: z.string(),
  event: z.string(),
  type: eventTypeSchema,
  timestamp: z.string(),
  received_at: z.string(),
  anonymous_id: z.string(),
  user_id: nullableString,
  person_id: z.string(),
  session_id: z.string(),
  screen: screenSchema,
  properties: z.record(z.string(), z.unknown()),
  context: contextSchema,
  element: z.optional(z.nullable(elementSchema)),
  network: z.optional(z.nullable(networkSchema)),
})
export type PathEvent = z.infer<typeof eventSchema>

export const livePageSchema = z.looseObject({
  events: z.array(eventSchema),
  next_cursor: z.nullable(z.string()),
})
export type LivePage = z.infer<typeof livePageSchema>

const rawLivePageSchema = z.looseObject({
  events: z.array(z.unknown()),
  next_cursor: z.nullable(z.string()),
})

/**
 * Decodes a live page, skipping individual events this dashboard cannot read
 * (for example a new event type from a newer server) instead of failing the page.
 */
export function decodeLivePage(body: unknown): LivePage {
  const page = rawLivePageSchema.parse(body)
  return { ...page, events: parseEach(eventSchema, page.events) }
}

/** The items that match `schema`; the rest are skipped, not fatal. */
export function parseEach<T>(
  schema: z.ZodMiniType<T>,
  items: readonly unknown[],
): T[] {
  return items.flatMap((candidate) => {
    const result = schema.safeParse(candidate)
    return result.success ? [result.data] : []
  })
}

export const projectSchema = z.looseObject({
  id: z.string(),
  name: z.string(),
  /** owner, admin, editor or viewer; older servers omit it. */
  role: z.optional(z.string()),
})
export type Project = z.infer<typeof projectSchema>

export const meSchema = z.looseObject({
  user: z.looseObject({ id: z.string(), email: z.string() }),
  projects: z.array(projectSchema),
})
export type Me = z.infer<typeof meSchema>

export const emptyBody = z.optional(z.unknown())
