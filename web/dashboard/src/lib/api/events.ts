import { apiRequest } from "./index"
import {
  eventSchema,
  livePageSchema,
  type LivePage,
  type PathEvent,
} from "./schemas"

export const LIVE_PAGE_LIMIT = 100

export function fetchLiveEvents(
  projectId: string,
  { after, signal }: { after?: string | null; signal?: AbortSignal } = {},
): Promise<LivePage> {
  const search = new URLSearchParams({ limit: String(LIVE_PAGE_LIMIT) })
  if (after) search.set("after", after)
  return apiRequest(
    `/projects/${encodeURIComponent(projectId)}/events/live?${search.toString()}`,
    { signal, decode: (body) => livePageSchema.parse(body) },
  )
}

export function fetchEvent(
  projectId: string,
  eventId: string,
  { signal }: { signal?: AbortSignal } = {},
): Promise<PathEvent> {
  return apiRequest(
    `/projects/${encodeURIComponent(projectId)}/events/${encodeURIComponent(eventId)}`,
    { signal, decode: (body) => eventSchema.parse(body) },
  )
}
