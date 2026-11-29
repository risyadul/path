import * as z from "zod/mini"
import { apiBytes, apiRequest, projectPath } from "./index"

export const REPLAYS_PAGE_LIMIT = 50

const nullableString = z.optional(z.nullable(z.string()))

const replaySummarySchema = z.looseObject({
  session_id: z.string(),
  started_at: z.string(),
  ended_at: z.string(),
  duration_ms: z.number(),
  person_id: z.string(),
  user_id: nullableString,
  anonymous_id: z.string(),
  chunk_count: z.number(),
  screens: z.array(z.string()),
  frame_count: z.number(),
  secure_frame_count: z.number(),
  touch_count: z.number(),
  event_count: z.number(),
  byte_size: z.number(),
  app_version: z.string(),
  os_name: z.string(),
  os_version: z.string(),
  device_model: z.string(),
  sdk_name: z.string(),
  sdk_version: z.string(),
})
export type ReplaySummary = z.infer<typeof replaySummarySchema>

const replaysPageSchema = z.looseObject({
  replays: z.array(replaySummarySchema),
  next_cursor: z.nullable(z.string()),
})
export type ReplaysPage = z.infer<typeof replaysPageSchema>

const replayEventSchema = z.looseObject({
  event_id: z.string(),
  event: z.string(),
  type: z.string(),
  timestamp: z.string(),
  screen_name: nullableString,
  rage: z.boolean(),
  dead: z.boolean(),
})
export type ReplayEvent = z.infer<typeof replayEventSchema>

const chunkRefSchema = z.looseObject({
  index: z.number(),
  started_at: z.string(),
  ended_at: z.string(),
  byte_size: z.number(),
  url: z.string(),
})
export type ReplayChunkRef = z.infer<typeof chunkRefSchema>

const manifestSchema = z.looseObject({
  replay: replaySummarySchema,
  chunks: z.array(chunkRefSchema),
  events: z.array(replayEventSchema),
  events_truncated: z.boolean(),
})
export type ReplayManifest = z.infer<typeof manifestSchema>

export type ReplaysFilter = {
  from: string
  to: string
  personId?: string
  screen?: string
}

export function replaysSearchParams(
  filter: ReplaysFilter,
  cursor?: string | null,
): URLSearchParams {
  const params = new URLSearchParams({
    date_from: filter.from,
    date_to: filter.to,
    limit: String(REPLAYS_PAGE_LIMIT),
  })
  if (filter.personId) params.set("person_id", filter.personId)
  if (filter.screen) params.set("screen", filter.screen)
  if (cursor) params.set("cursor", cursor)
  return params
}

export function fetchReplays(
  projectId: string,
  filter: ReplaysFilter,
  { cursor, signal }: { cursor?: string | null; signal?: AbortSignal } = {},
): Promise<ReplaysPage> {
  return apiRequest(
    `${projectPath(projectId)}/replays?${replaysSearchParams(filter, cursor)}`,
    { signal, decode: (body) => replaysPageSchema.parse(body) },
  )
}

export function fetchReplayManifest(
  projectId: string,
  sessionId: string,
  { signal }: { signal?: AbortSignal } = {},
): Promise<ReplayManifest> {
  return apiRequest(
    `${projectPath(projectId)}/replays/${encodeURIComponent(sessionId)}`,
    { signal, decode: (body) => manifestSchema.parse(body) },
  )
}

/** Chunk paths in a manifest are absolute (`/api/v1/projects/…`). */
const API_PREFIX = /^\/api\/v1(?=\/)/

export function fetchReplayChunk(
  chunkUrl: string,
  { signal }: { signal?: AbortSignal } = {},
): Promise<Uint8Array> {
  const path = chunkUrl.replace(API_PREFIX, "")
  if (!path.startsWith("/projects/")) {
    return Promise.reject(new TypeError("Unexpected replay chunk URL"))
  }
  return apiBytes(path as `/${string}`, { signal })
}

export function chunkCacheKey(chunkUrl: string) {
  return ["replay-chunk", chunkUrl] as const
}
