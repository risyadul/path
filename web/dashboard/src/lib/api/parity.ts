import * as z from "zod/mini"
import { apiRequest, projectPath } from "./index"

/** Consecutive days within tolerance the M5 cutover gate requires. */
export const PARITY_GATE_DAYS = 14

const paritySchema = z.looseObject({
  status: z.enum(["pass", "fail", "insufficient_data", "stale"]),
  required_days: z.number(),
  days_collected: z.number(),
  passing_streak_days: z.number(),
  tolerance: z.number(),
  top_n: z.number(),
  window: z.nullable(z.looseObject({ from: z.string(), to: z.string() })),
  last_computed_at: z.nullable(z.string()),
  stale: z.boolean(),
  events: z.array(
    z.looseObject({
      event: z.string(),
      rank: z.number(),
      source_total: z.number(),
      path_total: z.number(),
      max_abs_diff_ratio: z.nullable(z.number()),
      days_within: z.number(),
      days_evaluated: z.number(),
      within_tolerance: z.boolean(),
      daily: z.array(
        z.looseObject({
          day: z.string(),
          source_count: z.number(),
          path_count: z.number(),
          diff_ratio: z.nullable(z.number()),
          within: z.boolean(),
        }),
      ),
    }),
  ),
  path_only: z.array(z.looseObject({ event: z.string(), count: z.number() })),
  source_only: z.array(z.looseObject({ event: z.string(), count: z.number() })),
})

export type ParityReport = z.infer<typeof paritySchema>
export type ParityEvent = ParityReport["events"][number]
export type ParityDay = ParityEvent["daily"][number]
export type ParityStatus = ParityReport["status"]

export function fetchParity(
  projectId: string,
  { days = PARITY_GATE_DAYS, signal }: { days?: number; signal?: AbortSignal },
): Promise<ParityReport> {
  return apiRequest(
    `${projectPath(projectId)}/parity?${new URLSearchParams({ days: String(days) })}`,
    { signal, decode: (body) => paritySchema.parse(body) },
  )
}
