import { EVENT_TYPES, type EventType } from "@/lib/api/schemas"

/**
 * Live filters live in the URL so a view can be shared and survives reloads:
 * `/live?q=order&type=track,network_error`.
 */
export type LiveSearch = { q?: string; type?: string }

const MAX_QUERY_LENGTH = 255

export function parseTypes(value: string | undefined): EventType[] {
  if (!value) return []
  const requested = new Set(value.split(","))
  return EVENT_TYPES.filter((type) => requested.has(type))
}

export function formatTypes(types: Iterable<EventType>): string | undefined {
  const selected = new Set(types)
  const value = EVENT_TYPES.filter((type) => selected.has(type)).join(",")
  return value === "" ? undefined : value
}

export function validateLiveSearch(
  search: Record<string, unknown>,
): LiveSearch {
  const q =
    typeof search.q === "string" && search.q.trim() !== ""
      ? search.q.slice(0, MAX_QUERY_LENGTH)
      : undefined
  const type =
    typeof search.type === "string"
      ? formatTypes(parseTypes(search.type))
      : undefined
  return { q, type }
}
