import * as z from "zod/mini"
import { apiRequest, projectPath } from "./index"
import { eventSchema, parseEach, type PathEvent } from "./schemas"

export const PERSONS_PAGE_LIMIT = 50
export const PERSON_EVENTS_PAGE_LIMIT = 100

const nullableString = z.optional(z.nullable(z.string()))

const personSummarySchema = z.looseObject({
  person_id: z.string(),
  user_id: nullableString,
  first_seen: z.string(),
  last_seen: z.string(),
  event_count: z.number(),
})
export type PersonSummary = z.infer<typeof personSummarySchema>

const personsPageSchema = z.looseObject({
  persons: z.array(personSummarySchema),
  next_cursor: z.nullable(z.string()),
})
export type PersonsPage = z.infer<typeof personsPageSchema>

const personSchema = z.looseObject({
  person_id: z.string(),
  user_id: nullableString,
  anonymous_ids: z.array(z.string()),
  first_seen: z.string(),
  last_seen: z.string(),
  event_count: z.number(),
  properties: z.optional(z.nullable(z.record(z.string(), z.unknown()))),
  last_context: z.optional(z.nullable(z.record(z.string(), z.unknown()))),
})
export type Person = z.infer<typeof personSchema>

export type PersonEventsPage = {
  events: PathEvent[]
  next_cursor: string | null
}

const rawEventsPageSchema = z.looseObject({
  events: z.array(z.unknown()),
  next_cursor: z.nullable(z.string()),
})

/** Builds the query string for the person list; empty values are left out. */
export function personsSearchParams({
  search,
  cursor,
}: {
  search?: string
  cursor?: string | null
}): URLSearchParams {
  const params = new URLSearchParams({ limit: String(PERSONS_PAGE_LIMIT) })
  const needle = search?.trim()
  if (needle) params.set("search", needle)
  if (cursor) params.set("cursor", cursor)
  return params
}

export function fetchPersons(
  projectId: string,
  options: { search?: string; cursor?: string | null; signal?: AbortSignal },
): Promise<PersonsPage> {
  const params = personsSearchParams(options)
  return apiRequest(`${projectPath(projectId)}/persons?${params}`, {
    signal: options.signal,
    decode: (body) => personsPageSchema.parse(body),
  })
}

export function fetchPerson(
  projectId: string,
  personId: string,
  { signal }: { signal?: AbortSignal } = {},
): Promise<Person> {
  return apiRequest(
    `${projectPath(projectId)}/persons/${encodeURIComponent(personId)}`,
    { signal, decode: (body) => personSchema.parse(body) },
  )
}

export function fetchPersonEvents(
  projectId: string,
  personId: string,
  { before, signal }: { before?: string | null; signal?: AbortSignal } = {},
): Promise<PersonEventsPage> {
  const params = new URLSearchParams({
    limit: String(PERSON_EVENTS_PAGE_LIMIT),
  })
  if (before) params.set("before", before)
  return apiRequest(
    `${projectPath(projectId)}/persons/${encodeURIComponent(personId)}/events?${params}`,
    {
      signal,
      decode: (body) => {
        const page = rawEventsPageSchema.parse(body)
        return {
          next_cursor: page.next_cursor,
          events: parseEach(eventSchema, page.events),
        }
      },
    },
  )
}
