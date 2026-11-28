import { NativeSelect } from "@/components/native-select"
import { SegmentedControl } from "@/components/segmented-control"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  MAX_CONDITIONS,
  MAX_VALUE_LENGTH,
  RULE_FIELDS,
  type DefinedRule,
  type RuleCondition,
  type RuleMatch,
} from "@/lib/api/defined-events"
import { PlusIcon, XIcon } from "lucide-react"
import { useId } from "react"
import {
  changeField,
  emptyCondition,
  FIELD_LABELS,
  OP_LABELS,
  opsFor,
} from "./rule"

const PLACEHOLDERS: Partial<Record<RuleCondition["field"], string>> = {
  screen_name: "Home",
  element_selector: "CardView#cvPickup",
  element_path_id: "home.pickup",
  element_target_text: "Book pickup",
  event: "$tap",
  type: "autocapture",
}

/**
 * Rows of field · operator · value. Every change produces a new rule; the
 * parent owns it. Values are checked by the API (selector syntax included).
 */
export function ConditionBuilder({
  rule,
  onChange,
  readOnly,
}: {
  rule: DefinedRule
  onChange: (rule: DefinedRule) => void
  readOnly: boolean
}) {
  const id = useId()
  const setConditions = (conditions: RuleCondition[]) => {
    onChange({ ...rule, conditions })
  }
  const update = (index: number, next: RuleCondition) => {
    setConditions(rule.conditions.map((c, i) => (i === index ? next : c)))
  }
  const usesSelector = rule.conditions.some(
    (condition) => condition.op === "matches_selector",
  )

  return (
    <fieldset className="grid gap-3" disabled={readOnly}>
      <legend className="sr-only">Conditions</legend>
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <span className="text-text-muted">Match</span>
        <SegmentedControl<RuleMatch>
          label="Match"
          value={rule.match}
          options={[
            { value: "all", label: "All conditions" },
            { value: "any", label: "Any condition" },
          ]}
          onChange={(match) => {
            onChange({ ...rule, match })
          }}
        />
      </div>
      <ol className="grid gap-2" aria-label="Conditions">
        {rule.conditions.map((condition, index) => {
          const number = String(index + 1)
          return (
            <li
              // Conditions have no identity beyond their position.
              key={index}
              className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1.5 border-b border-rule pb-2 last:border-b-0 sm:grid-cols-[9.5rem_9.5rem_minmax(0,1fr)_auto]"
            >
              <NativeSelect
                aria-label={`Condition ${number} field`}
                value={condition.field}
                onChange={(event) => {
                  update(
                    index,
                    changeField(
                      condition,
                      event.target.value as RuleCondition["field"],
                    ),
                  )
                }}
              >
                {RULE_FIELDS.map((field) => (
                  <option key={field} value={field}>
                    {FIELD_LABELS[field]}
                  </option>
                ))}
              </NativeSelect>
              <NativeSelect
                aria-label={`Condition ${number} operator`}
                className="max-sm:col-start-1"
                value={condition.op}
                onChange={(event) => {
                  update(index, {
                    ...condition,
                    op: event.target.value as RuleCondition["op"],
                  })
                }}
              >
                {opsFor(condition.field).map((op) => (
                  <option key={op} value={op}>
                    {OP_LABELS[op]}
                  </option>
                ))}
              </NativeSelect>
              <Input
                aria-label={`Condition ${number} value`}
                className="font-mono text-xs max-sm:col-start-1 md:text-xs"
                spellCheck={false}
                autoComplete="off"
                maxLength={MAX_VALUE_LENGTH}
                placeholder={PLACEHOLDERS[condition.field] ?? ""}
                aria-describedby={
                  condition.op === "matches_selector"
                    ? `${id}-selector-help`
                    : undefined
                }
                value={condition.value}
                onChange={(event) => {
                  update(index, { ...condition, value: event.target.value })
                }}
              />
              <Button
                variant="ghost"
                size="icon-sm"
                className="max-sm:col-start-2 max-sm:row-start-1"
                aria-label={`Remove condition ${number}`}
                title="Remove condition"
                disabled={rule.conditions.length === 1}
                onClick={() => {
                  setConditions(rule.conditions.filter((_, i) => i !== index))
                }}
              >
                <XIcon />
              </Button>
            </li>
          )
        })}
      </ol>
      {rule.conditions.length < MAX_CONDITIONS ? (
        <Button
          variant="outline"
          size="sm"
          className="justify-self-start border-dashed border-rule-strong bg-transparent text-text-muted"
          onClick={() => {
            setConditions([...rule.conditions, emptyCondition()])
          }}
        >
          <PlusIcon aria-hidden="true" />
          Add condition
        </Button>
      ) : null}
      {usesSelector ? (
        <p id={`${id}-selector-help`} className="text-xs text-text-muted">
          Selector segments are{" "}
          <code className="font-mono text-text">Class:eq(n)#entry</code>, any
          part optional, joined by{" "}
          <code className="font-mono text-text">&gt;</code> for a direct parent.{" "}
          <code className="font-mono text-text">…</code> skips any number of
          levels; start with <code className="font-mono text-text">[root]</code>{" "}
          to anchor at the window. The last segment is the tapped element.
        </p>
      ) : null}
    </fieldset>
  )
}
