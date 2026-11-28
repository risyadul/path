import {
  MAX_CONDITIONS,
  MAX_VALUE_LENGTH,
  RULE_FIELDS,
  RULE_MATCHES,
  RULE_OPS,
  type DefinedRule,
} from "@/lib/api/defined-events"
import * as z from "zod/mini"
import { definedIdSchema } from "../pickers/event-ref"

export const MAX_DATA_QUERY_LENGTH = 200

/** A rule being written, before it has a name or is saved. */
export type DataDraft = { name?: string; rule: DefinedRule }

/**
 * `/data?q=pickup` lists definitions and names; `edit=<id>` opens a defined
 * event in the drawer and `draft={"rule":…}` opens a new one pre-filled (the
 * "Define from this tap" link).
 */
export type DataSearch = {
  q?: string
  edit?: string
  draft?: DataDraft
}

const draftSchema = z.object({
  name: z.optional(z.string().check(z.maxLength(200))),
  rule: z.object({
    version: z.literal(1),
    match: z.enum(RULE_MATCHES),
    conditions: z
      .array(
        z.object({
          field: z.enum(RULE_FIELDS),
          op: z.enum(RULE_OPS),
          value: z.string().check(z.maxLength(MAX_VALUE_LENGTH)),
        }),
      )
      .check(z.minLength(1), z.maxLength(MAX_CONDITIONS)),
  }),
})

const schema = z.object({
  q: z.catch(
    z.optional(z.string().check(z.maxLength(MAX_DATA_QUERY_LENGTH))),
    undefined,
  ),
  edit: z.catch(z.optional(definedIdSchema), undefined),
  draft: z.catch(z.optional(draftSchema), undefined),
})

export function validateDataSearch(
  search: Record<string, unknown>,
): DataSearch {
  const parsed = schema.parse(search)
  return {
    q: parsed.q?.trim() ? parsed.q : undefined,
    // One drawer at a time: an edit link wins over a draft.
    edit: parsed.edit?.toLowerCase(),
    draft: parsed.edit ? undefined : parsed.draft,
  }
}
