import * as z from "zod/mini"
import type { ApiEventRef } from "@/lib/api/analysis"
import { nameSchema } from "../query/query-search"

/**
 * What a series, funnel step or retention event counts: a stored event name
 * or a defined event (by ID). In the URL a series is
 * `{"event":"Order Created",…}` or `{"defined":"<uuid>",…}`.
 */
export type EventRef = { event: string } | { defined: string }

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

export const definedIdSchema = z.string().check(z.regex(UUID))

/** Object fields for a URL item that names an event either way. */
export const eventRefShape = {
  event: z.optional(nameSchema),
  defined: z.optional(definedIdSchema),
}

/** The reference in a parsed URL item, or `null` unless exactly one is set. */
export function refOf(item: {
  event?: string | undefined
  defined?: string | undefined
}): EventRef | null {
  if (item.event !== undefined && item.defined === undefined)
    return { event: item.event }
  if (item.defined !== undefined && item.event === undefined)
    return { defined: item.defined.toLowerCase() }
  return null
}

export const isDefinedRef = (ref: EventRef): ref is { defined: string } =>
  "defined" in ref

/** The stored event name, for property pickers; `undefined` for defined events. */
export const rawEventOf = (ref: EventRef | null | undefined) =>
  ref && !isDefinedRef(ref) ? ref.event : undefined

/** A stable key: "e:Order Created" or "d:<uuid>". */
export const refKey = (ref: EventRef) =>
  isDefinedRef(ref) ? `d:${ref.defined}` : `e:${ref.event}`

export const sameRef = (a: EventRef | null | undefined, b: EventRef) =>
  a !== null && a !== undefined && refKey(a) === refKey(b)

/** The API form: `{event}` or `{defined_event_id}`. */
export const refBody = (ref: EventRef): ApiEventRef =>
  isDefinedRef(ref) ? { defined_event_id: ref.defined } : { event: ref.event }

/**
 * Display name: the event name, or the defined event's name once loaded
 * (`names` maps IDs to names). A deleted defined event reads as such.
 */
export function refLabel(
  ref: EventRef,
  names: ReadonlyMap<string, string> | undefined,
): string {
  if (!isDefinedRef(ref)) return ref.event
  if (!names) return "Defined event"
  return names.get(ref.defined) ?? "Deleted defined event"
}

/**
 * `item` pointing at `ref` instead of its current event. `T` is a union of
 * both reference kinds (a series or a step), so the result is still a `T`.
 */
export function withRef<T extends EventRef>(item: T, ref: EventRef): T {
  const rest: Record<string, unknown> = { ...item }
  delete rest.event
  delete rest.defined
  return { ...rest, ...ref } as T
}
