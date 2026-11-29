import * as z from "zod/mini"
import { apiRequest, projectPath } from "./index"

export const REPLAY_QUALITIES = ["low", "medium", "high"] as const
export type ReplayQuality = (typeof REPLAY_QUALITIES)[number]
export const MASK_MATCH_KEYS = ["path_id", "selector", "class"] as const
export type MaskMatchKey = (typeof MASK_MATCH_KEYS)[number]

const maskingRuleSchema = z.looseObject({
  match: z.looseObject({
    class: z.optional(z.string()),
    path_id: z.optional(z.string()),
    selector: z.optional(z.string()),
  }),
  action: z.enum(["mask", "unmask"]),
})
export type MaskingRule = z.infer<typeof maskingRuleSchema>

const settingsSchema = z.looseObject({
  replay: z.looseObject({
    enabled: z.boolean(),
    sample_rate: z.number(),
    max_fps: z.number(),
    quality_wifi: z.enum(REPLAY_QUALITIES),
    quality_cellular: z.enum(REPLAY_QUALITIES),
    cellular_allowed: z.boolean(),
    retention_days: z.number(),
  }),
  masking_rules: z.array(maskingRuleSchema),
  blocked_app_versions: z.array(z.string()),
  kill_switch: z.boolean(),
  updated_at: z.optional(z.nullable(z.string())),
})
export type ProjectSettings = z.infer<typeof settingsSchema>
export type ProjectSettingsInput = Omit<ProjectSettings, "updated_at">

export const settingsQueryKey = (projectId: string) =>
  ["settings", projectId] as const

export function fetchSettings(
  projectId: string,
  { signal }: { signal?: AbortSignal } = {},
): Promise<ProjectSettings> {
  return apiRequest(`${projectPath(projectId)}/settings`, {
    signal,
    decode: (body) => settingsSchema.parse(body),
  })
}

/** The settings ETag: the quoted updated_at, or "none" before the first save. */
export function settingsETag(updatedAt: string | null | undefined): string {
  return `"${updatedAt ?? "none"}"`
}

/**
 * Saves settings based on the version that was loaded. The API answers 409
 * `settings_conflict` when someone else saved since then.
 */
export function saveSettings(
  projectId: string,
  settings: ProjectSettingsInput,
  basedOn: string | null | undefined,
): Promise<ProjectSettings> {
  return apiRequest(`${projectPath(projectId)}/settings`, {
    method: "PUT",
    headers: {
      "Content-Type": "application/json",
      "If-Match": settingsETag(basedOn),
    },
    body: JSON.stringify(settings),
    decode: (body) => settingsSchema.parse(body),
  })
}
