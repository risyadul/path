import type {
  DefinedRule,
  RuleCondition,
  RuleField,
  RuleOp,
} from "@/lib/api/defined-events"
import type { PathEvent } from "@/lib/api/schemas"

export const FIELD_LABELS: Record<RuleField, string> = {
  screen_name: "Screen",
  element_selector: "Selector",
  element_path_id: "Stable ID",
  element_target_text: "Element text",
  element_target_class: "Element class",
  element_target_res_id: "Resource ID",
  event: "Event name",
  type: "Event type",
}

export const OP_LABELS: Record<RuleOp, string> = {
  eq: "is",
  contains: "contains",
  starts_with: "starts with",
  ends_with: "ends with",
  matches_selector: "matches selector",
}

/** Short symbols for one-line rule summaries. */
const OP_SYMBOLS: Record<RuleOp, string> = {
  eq: "=",
  contains: "∋",
  starts_with: "^",
  ends_with: "$",
  matches_selector: "≈",
}

const TEXT_OPS: readonly RuleOp[] = [
  "eq",
  "contains",
  "starts_with",
  "ends_with",
]

/** Operators that make sense for a field; selector matching only for selectors. */
export function opsFor(field: RuleField): readonly RuleOp[] {
  return field === "element_selector"
    ? ["matches_selector", ...TEXT_OPS]
    : TEXT_OPS
}

export function emptyCondition(
  field: RuleField = "screen_name",
): RuleCondition {
  return {
    field,
    op: field === "element_selector" ? "matches_selector" : "eq",
    value: "",
  }
}

export function emptyRule(): DefinedRule {
  return { version: 1, match: "all", conditions: [emptyCondition()] }
}

/** A condition with a new field, keeping the operator when it still applies. */
export function changeField(
  condition: RuleCondition,
  field: RuleField,
): RuleCondition {
  const op = opsFor(field).includes(condition.op)
    ? condition.op
    : emptyCondition(field).op
  return { ...condition, field, op }
}

/**
 * A selector pattern for a captured selector that survives layout changes:
 * the tapped element's class and resource entry ("CardView#cvPickup") when it
 * has one, otherwise the full path from the root.
 */
export function suggestSelector(captured: string): string {
  const segments = captured.split(">")
  const target = segments.at(-1) ?? captured
  const hash = target.indexOf("#")
  if (hash > 0) {
    const entry = target.slice(hash + 1)
    const head = target.slice(0, hash)
    const eq = head.lastIndexOf(":eq(")
    const className = eq >= 0 ? head.slice(0, eq) : head
    return className ? `${className}#${entry}` : `#${entry}`
  }
  // A cut selector starts with "…": match its known suffix.
  if (segments[0] === "…" || segments[0] === "...") {
    return segments.slice(1).join(">")
  }
  return captured
}

/**
 * Pre-fills a rule from a captured tap: the same gesture on the same screen,
 * identified by its stable ID when the app set one, otherwise by selector.
 */
export function ruleFromEvent(event: PathEvent): DefinedRule {
  const conditions: RuleCondition[] = [
    { field: "event", op: "eq", value: event.event },
  ]
  if (event.screen.name) {
    conditions.push({
      field: "screen_name",
      op: "eq",
      value: event.screen.name,
    })
  }
  const element = event.element
  if (element?.path_id) {
    conditions.push({
      field: "element_path_id",
      op: "eq",
      value: element.path_id,
    })
  } else if (element?.selector) {
    conditions.push({
      field: "element_selector",
      op: "matches_selector",
      value: suggestSelector(element.selector),
    })
  }
  return { version: 1, match: "all", conditions }
}

/** A suggested name: "Tap · Book pickup · Home". */
export function nameFromEvent(event: PathEvent): string {
  const gesture = event.event === "$long_press" ? "Long press" : "Tap"
  const target =
    event.element?.target.text ??
    event.element?.target.res_id ??
    event.element?.target.class ??
    null
  return [gesture, target, event.screen.name].filter(Boolean).join(" · ")
}

/** Rules can be previewed or saved once every condition has a value. */
export function isComplete(rule: DefinedRule): boolean {
  return (
    rule.conditions.length > 0 &&
    rule.conditions.every((condition) => condition.value.trim() !== "")
  )
}

/** "event = $tap · screen = Home · selector ≈ CardView#cvPickup" (any: "or"). */
export function ruleSummary(rule: DefinedRule): string {
  const parts = rule.conditions.map(
    ({ field, op, value }) =>
      `${FIELD_LABELS[field].toLowerCase()} ${OP_SYMBOLS[op]} ${value}`,
  )
  return parts.join(rule.match === "all" ? " · " : " or ")
}
