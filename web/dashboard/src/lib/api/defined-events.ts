import * as z from "zod/mini"
import { apiRequest, projectPath } from "./index"
import { parseEach } from "./schemas"

/*
 * Defined events: saved rules over stored events (mostly autocapture taps
 * and screens), resolved by the API at query time so they also cover data
 * captured before the rule existed. See spec/openapi/api.v1.yaml.
 */

export const RULE_FIELDS = [
  "screen_name",
  "element_selector",
  "element_path_id",
  "element_target_text",
  "element_target_class",
  "element_target_res_id",
  "event",
  "type",
] as const
export type RuleField = (typeof RULE_FIELDS)[number]

export const RULE_OPS = [
  "eq",
  "contains",
  "starts_with",
  "ends_with",
  "matches_selector",
] as const
export type RuleOp = (typeof RULE_OPS)[number]

export const RULE_MATCHES = ["all", "any"] as const
export type RuleMatch = (typeof RULE_MATCHES)[number]

export const MAX_CONDITIONS = 20
export const MAX_VALUE_LENGTH = 255

export type RuleCondition = { field: RuleField; op: RuleOp; value: string }

export type DefinedRule = {
  version: 1
  match: RuleMatch
  conditions: RuleCondition[]
}

const conditionSchema = z.object({
  field: z.enum(RULE_FIELDS),
  op: z.enum(RULE_OPS),
  value: z.string().check(z.maxLength(MAX_VALUE_LENGTH)),
})

export const ruleSchema = z.object({
  version: z.literal(1),
  match: z.enum(RULE_MATCHES),
  conditions: z.array(conditionSchema).check(z.maxLength(MAX_CONDITIONS)),
})

const definedEventSchema = z.looseObject({
  id: z.string(),
  name: z.string(),
  description: z.optional(z.string()),
  rule: ruleSchema,
  updated_at: z.optional(z.string()),
})
export type DefinedEvent = z.infer<typeof definedEventSchema>

const listSchema = z.looseObject({ defined_events: z.array(z.unknown()) })

export type DefinedEventInput = {
  name: string
  description: string
  rule: DefinedRule
}

export const definedEventsQueryKey = (projectId: string) =>
  ["defined-events", projectId] as const

export function fetchDefinedEvents(
  projectId: string,
  { signal }: { signal?: AbortSignal } = {},
): Promise<DefinedEvent[]> {
  return apiRequest(`${projectPath(projectId)}/defined-events`, {
    signal,
    decode: (body) =>
      parseEach(definedEventSchema, listSchema.parse(body).defined_events),
  })
}

function send(
  method: "POST" | "PUT",
  path: `/${string}`,
  input: DefinedEventInput,
): Promise<DefinedEvent> {
  return apiRequest(path, {
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
    decode: (body) => definedEventSchema.parse(body),
  })
}

export function createDefinedEvent(
  projectId: string,
  input: DefinedEventInput,
): Promise<DefinedEvent> {
  return send("POST", `${projectPath(projectId)}/defined-events`, input)
}

export function updateDefinedEvent(
  projectId: string,
  id: string,
  input: DefinedEventInput,
): Promise<DefinedEvent> {
  return send(
    "PUT",
    `${projectPath(projectId)}/defined-events/${encodeURIComponent(id)}`,
    input,
  )
}

export function deleteDefinedEvent(
  projectId: string,
  id: string,
): Promise<unknown> {
  return apiRequest(
    `${projectPath(projectId)}/defined-events/${encodeURIComponent(id)}`,
    { method: "DELETE", decode: (body) => body },
  )
}

const nullableString = z.optional(z.nullable(z.string()))

const sampleSchema = z.looseObject({
  event_id: z.string(),
  event: z.string(),
  type: z.string(),
  timestamp: z.string(),
  screen_name: z.string(),
  selector: z.string(),
  path_id: nullableString,
  target_text: nullableString,
  target_class: z.optional(z.string()),
  target_res_id: nullableString,
})
export type PreviewSample = z.infer<typeof sampleSchema>

const previewSchema = z.looseObject({
  total: z.number(),
  days: z.array(z.looseObject({ date: z.string(), count: z.number() })),
  samples: z.array(z.unknown()),
})
export type DefinedPreview = {
  total: number
  days: { date: string; count: number }[]
  samples: PreviewSample[]
}

/** Daily matches over the last 30 days and the newest matching events. */
export function previewDefinedEvent(
  projectId: string,
  rule: DefinedRule,
  signal?: AbortSignal,
): Promise<DefinedPreview> {
  return apiRequest(`${projectPath(projectId)}/defined-events/preview`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ rule }),
    signal,
    timeoutMs: 60_000,
    decode: (body) => {
      const parsed = previewSchema.parse(body)
      return {
        total: parsed.total,
        days: parsed.days,
        samples: parseEach(sampleSchema, parsed.samples),
      }
    },
  })
}
