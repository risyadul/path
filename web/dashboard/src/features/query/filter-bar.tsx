import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover"
import { NativeSelect } from "@/components/native-select"
import { propertyLabel } from "@/features/pickers/property-label"
import { PropertyList } from "@/features/pickers/property-picker"
import {
  FILTER_OPS,
  type Filter,
  type FilterOp,
  type PropertyRef,
} from "@/lib/api/analysis"
import { cn } from "@/lib/utils"
import { PlusIcon, XIcon } from "lucide-react"
import {
  useId,
  useRef,
  useState,
  type ReactNode,
  type SubmitEvent,
} from "react"
import { MAX_FILTERS, MAX_VALUE } from "./query-search"

export const OP_LABELS: Record<FilterOp, string> = {
  eq: "is",
  neq: "is not",
  contains: "contains",
  not_contains: "does not contain",
  set: "is set",
  not_set: "is not set",
}

const needsValue = (op: FilterOp) => op !== "set" && op !== "not_set"

/** "App version is 2.14.0" */
export function describeFilter(filter: Filter): string {
  const subject = `${propertyLabel(filter)} ${OP_LABELS[filter.op]}`
  return needsValue(filter.op) ? `${subject} ${filter.value ?? ""}` : subject
}

function FilterEditor({
  projectId,
  event,
  initial,
  onApply,
  onCancel,
}: {
  projectId: string
  event?: string
  initial: Filter | null
  onApply: (filter: Filter) => void
  onCancel: () => void
}) {
  const formId = useId()
  const [property, setProperty] = useState<PropertyRef | null>(
    initial ? { kind: initial.kind, key: initial.key } : null,
  )
  const [op, setOp] = useState<FilterOp>(initial?.op ?? "eq")
  const [value, setValue] = useState(initial?.value ?? "")
  const containerRef = useRef<HTMLDivElement>(null)

  // The step's control unmounts on switch; move focus to the next one.
  const focusNext = (...selectors: string[]) => {
    requestAnimationFrame(() => {
      for (const selector of selectors) {
        const target =
          containerRef.current?.querySelector<HTMLElement>(selector)
        if (target) {
          target.focus()
          return
        }
      }
    })
  }

  if (!property) {
    return (
      <div ref={containerRef}>
        <PropertyList
          projectId={projectId}
          event={event}
          value={null}
          label="Search properties to filter by"
          onSelect={(next) => {
            setProperty(next)
            focusNext("input:not([role=combobox])", "select")
          }}
        />
      </div>
    )
  }

  const submit = (formEvent: SubmitEvent<HTMLFormElement>) => {
    formEvent.preventDefault()
    onApply(
      needsValue(op)
        ? { ...property, op, value: value.trim() }
        : { ...property, op },
    )
  }

  return (
    <div ref={containerRef}>
      <form
        aria-label="Edit filter"
        onSubmit={submit}
        className="grid gap-3 p-3"
      >
        <div className="flex items-center justify-between gap-2">
          <span className="min-w-0 truncate font-mono text-xs font-medium">
            {propertyLabel(property)}
          </span>
          <Button
            type="button"
            variant="link"
            size="xs"
            onClick={() => {
              setProperty(null)
              focusNext("[role=combobox]")
            }}
          >
            Change property
          </Button>
        </div>
        <div className="grid gap-1">
          <label htmlFor={`${formId}-op`} className="caps">
            Condition
          </label>
          <NativeSelect
            id={`${formId}-op`}
            value={op}
            onChange={(selectEvent) => {
              setOp(selectEvent.target.value as FilterOp)
            }}
          >
            {FILTER_OPS.map((option) => (
              <option key={option} value={option}>
                {OP_LABELS[option]}
              </option>
            ))}
          </NativeSelect>
        </div>
        {needsValue(op) ? (
          <div className="grid gap-1">
            <label htmlFor={`${formId}-value`} className="caps">
              Value
            </label>
            <Input
              id={`${formId}-value`}
              autoComplete="off"
              spellCheck={false}
              className="font-mono text-xs md:text-xs"
              value={value}
              maxLength={MAX_VALUE}
              onChange={(inputEvent) => {
                setValue(inputEvent.target.value)
              }}
            />
          </div>
        ) : null}
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" size="sm" onClick={onCancel}>
            Cancel
          </Button>
          <Button type="submit" size="sm">
            Apply
          </Button>
        </div>
      </form>
    </div>
  )
}

function FilterPopover({
  projectId,
  event,
  filter,
  onApply,
  trigger,
  triggerLabel,
  triggerClassName,
}: {
  projectId: string
  event?: string
  filter: Filter | null
  onApply: (filter: Filter) => void
  trigger: ReactNode
  triggerLabel: string
  triggerClassName: string
}) {
  const [open, setOpen] = useState(false)
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger aria-label={triggerLabel} className={triggerClassName}>
        {trigger}
      </PopoverTrigger>
      <PopoverContent
        align="start"
        className="w-80 overflow-hidden p-0"
        onOpenAutoFocus={(focusEvent) => {
          const target = focusEvent.currentTarget
          if (!(target instanceof HTMLElement)) return
          const field = target.querySelector<HTMLElement>(
            "[role=combobox], input, select",
          )
          if (field) {
            focusEvent.preventDefault()
            field.focus()
          }
        }}
      >
        <FilterEditor
          projectId={projectId}
          event={event}
          initial={filter}
          onApply={(next) => {
            onApply(next)
            setOpen(false)
          }}
          onCancel={() => {
            setOpen(false)
          }}
        />
      </PopoverContent>
    </Popover>
  )
}

const chipClass =
  "inline-flex h-6 max-w-72 cursor-pointer items-center gap-1 rounded-l-sm border border-r-0 border-rule-strong bg-surface-raised pr-1.5 pl-2 text-xs transition-colors duration-(--duration-fast) ease-out hover:border-border hover:bg-surface-hover data-[state=open]:border-border"

/**
 * Filters as removable chips, each editable in place, plus an "Add filter"
 * control. `event` narrows the property list to one event's properties.
 */
export function FilterBar({
  projectId,
  filters,
  onChange,
  event,
  addLabel = "Add filter",
  scope,
  className,
}: {
  projectId: string
  filters: readonly Filter[]
  onChange: (filters: Filter[]) => void
  event?: string
  addLabel?: string
  /** Names what the filters apply to, for screen readers ("series A"). */
  scope: string
  className?: string
}) {
  return (
    <ul
      aria-label={`Filters for ${scope}`}
      className={cn("flex flex-wrap items-center gap-1.5", className)}
    >
      {filters.map((filter, index) => {
        const description = describeFilter(filter)
        return (
          <li
            key={`${filter.kind}:${filter.key}:${String(index)}`}
            className="flex"
          >
            <FilterPopover
              projectId={projectId}
              event={event}
              filter={filter}
              triggerLabel={`Edit filter: ${description}`}
              triggerClassName={chipClass}
              trigger={
                <span className="truncate">
                  <span className="font-medium">{propertyLabel(filter)}</span>{" "}
                  <span className="text-text-muted">
                    {OP_LABELS[filter.op]}
                  </span>
                  {needsValue(filter.op) ? (
                    <>
                      {" "}
                      <span className="font-mono">
                        {filter.value === "" ? "“”" : filter.value}
                      </span>
                    </>
                  ) : null}
                </span>
              }
              onApply={(next) => {
                onChange(filters.map((item, i) => (i === index ? next : item)))
              }}
            />
            <button
              type="button"
              aria-label={`Remove filter: ${description}`}
              title="Remove filter"
              onClick={() => {
                onChange(filters.filter((_, i) => i !== index))
              }}
              className="inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded-r-sm border border-rule-strong bg-surface-raised text-text-muted transition-colors duration-(--duration-fast) hover:border-border hover:bg-danger-tint hover:text-danger"
            >
              <XIcon aria-hidden="true" className="size-3" />
            </button>
          </li>
        )
      })}
      {filters.length < MAX_FILTERS ? (
        <li>
          <FilterPopover
            projectId={projectId}
            event={event}
            filter={null}
            triggerLabel={`${addLabel} to ${scope}`}
            triggerClassName="inline-flex h-6 cursor-pointer items-center gap-1 rounded-sm border border-dashed border-rule-strong px-2 text-xs text-text-muted transition-colors duration-(--duration-fast) ease-out hover:border-border hover:text-text data-[state=open]:border-border data-[state=open]:text-text"
            trigger={
              <>
                <PlusIcon aria-hidden="true" className="size-3" />
                {addLabel}
              </>
            }
            onApply={(next) => {
              onChange([...filters, next])
            }}
          />
        </li>
      ) : null}
    </ul>
  )
}
