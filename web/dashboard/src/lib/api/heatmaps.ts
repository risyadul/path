import * as z from "zod/mini"
import { apiRequest, projectPath } from "./index"

export const HEATMAP_KINDS = ["all", "rage", "dead"] as const
export type HeatmapKind = (typeof HEATMAP_KINDS)[number]

const nullableString = z.optional(z.nullable(z.string()))

const screenSchema = z.looseObject({
  screen_name: z.string(),
  taps: z.number(),
  rage_taps: z.number(),
  dead_taps: z.number(),
})
export type HeatmapScreen = z.infer<typeof screenSchema>

const boundsSchema = z.looseObject({
  x: z.number(),
  y: z.number(),
  w: z.number(),
  h: z.number(),
})

const elementSchema = z.looseObject({
  selector: z.string(),
  path_id: nullableString,
  target_class: z.string(),
  target_text: nullableString,
  taps: z.number(),
  rage_taps: z.number(),
  dead_taps: z.number(),
  persons: z.number(),
  bounds: z.nullable(boundsSchema),
})
export type HeatmapElement = z.infer<typeof elementSchema>

const heatmapSchema = z.looseObject({
  screen_name: z.string(),
  kind: z.enum(HEATMAP_KINDS),
  taps: z.number(),
  rage_taps: z.number(),
  dead_taps: z.number(),
  persons: z.number(),
  viewport: z.nullable(
    z.looseObject({ width_dp: z.number(), height_dp: z.number() }),
  ),
  elements: z.array(elementSchema),
  points: z.array(
    z.looseObject({ x_dp: z.number(), y_dp: z.number(), count: z.number() }),
  ),
  frame: z.nullable(
    z.looseObject({
      session_id: z.string(),
      chunk_index: z.number(),
      record_index: z.number(),
      captured_at: z.string(),
      chunk_url: z.string(),
    }),
  ),
})
export type Heatmap = z.infer<typeof heatmapSchema>

export function fetchHeatmapScreens(
  projectId: string,
  range: { from: string; to: string },
  { signal }: { signal?: AbortSignal } = {},
): Promise<HeatmapScreen[]> {
  const params = new URLSearchParams({
    date_from: range.from,
    date_to: range.to,
  })
  return apiRequest(`${projectPath(projectId)}/heatmaps/screens?${params}`, {
    signal,
    decode: (body) =>
      z.looseObject({ screens: z.array(screenSchema) }).parse(body).screens,
  })
}

export function fetchHeatmap(
  projectId: string,
  query: { from: string; to: string; screen: string; kind: HeatmapKind },
  { signal }: { signal?: AbortSignal } = {},
): Promise<Heatmap> {
  const params = new URLSearchParams({
    date_from: query.from,
    date_to: query.to,
    screen: query.screen,
    kind: query.kind,
  })
  return apiRequest(`${projectPath(projectId)}/heatmaps?${params}`, {
    signal,
    decode: (body) => heatmapSchema.parse(body),
  })
}
