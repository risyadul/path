import { Button } from "@/components/ui/button"
import {
  EventPicker,
  useDefinedEventNames,
} from "@/features/pickers/event-picker"
import {
  rawEventOf,
  refKey,
  refLabel,
  withRef,
} from "@/features/pickers/event-ref"
import { FilterBar } from "@/features/query/filter-bar"
import { dropEmptyFilters } from "@/features/query/query-search"
import { ArrowDownIcon, ArrowUpIcon, PlusIcon, XIcon } from "lucide-react"
import { useRef, useState, type KeyboardEvent } from "react"
import { MAX_STEPS, MIN_STEPS, type StepQuery } from "./funnels-search"

/** Moves the item at `from` to `to`, returning a new array. */
export function moveItem<T>(
  items: readonly T[],
  from: number,
  to: number,
): T[] {
  if (to < 0 || to >= items.length || from === to) return [...items]
  const next = [...items]
  const [item] = next.splice(from, 1)
  if (item !== undefined) next.splice(to, 0, item)
  return next
}

const stepNumber = (index: number) => String(index + 1).padStart(2, "0")

/**
 * Ordered funnel steps. Each step can be moved with its arrow buttons or
 * with Alt+↑/↓ while focus is inside the step; the move is announced.
 */
export function StepsEditor({
  projectId,
  steps,
  onChange,
}: {
  projectId: string
  steps: readonly StepQuery[]
  onChange: (steps: StepQuery[]) => void
}) {
  const listRef = useRef<HTMLOListElement>(null)
  const [announcement, setAnnouncement] = useState("")
  const definedNames = useDefinedEventNames(projectId)

  const move = (from: number, to: number, focusSelector?: string) => {
    if (to < 0 || to >= steps.length) return
    const moved = steps[from]
    onChange(moveItem(steps, from, to))
    if (moved) {
      setAnnouncement(
        `Moved ${refLabel(moved, definedNames)} to step ${String(to + 1)} of ${String(steps.length)}`,
      )
    }
    requestAnimationFrame(() => {
      const row = listRef.current?.querySelector<HTMLElement>(
        `[data-step-index="${String(to)}"]`,
      )
      const target =
        (focusSelector && row?.querySelector<HTMLElement>(focusSelector)) ||
        row?.querySelector<HTMLElement>("[data-step-event] button")
      target?.focus()
    })
  }

  const onRowKeyDown = (event: KeyboardEvent<HTMLLIElement>, index: number) => {
    if (
      !event.altKey ||
      (event.key !== "ArrowUp" && event.key !== "ArrowDown")
    ) {
      return
    }
    // Ignore keys from popovers, which bubble through React portals.
    if (
      !(event.target instanceof Node) ||
      !event.currentTarget.contains(event.target)
    ) {
      return
    }
    event.preventDefault()
    const active = document.activeElement
    const marker =
      active instanceof HTMLElement && active.dataset.stepControl
        ? `[data-step-control="${active.dataset.stepControl}"]`
        : undefined
    move(index, event.key === "ArrowUp" ? index - 1 : index + 1, marker)
  }

  const update = (index: number, patch: Partial<StepQuery>) => {
    onChange(
      steps.map((step, i) => {
        if (i !== index) return step
        return dropEmptyFilters({ ...step, ...patch })
      }),
    )
  }

  return (
    <div className="grid gap-3">
      <p className="text-xs text-text-muted">
        People must do the steps in this order. Reorder with the arrows or
        Alt+↑/↓.
      </p>
      {steps.length > 0 ? (
        <ol ref={listRef} aria-label="Funnel steps" className="grid">
          {steps.map((step, index) => (
            // Alt+↑/↓ is a shortcut for the focusable controls inside the step.
            // eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions
            <li
              key={`${String(index)}:${refKey(step)}`}
              data-step-index={index}
              onKeyDown={(event) => {
                onRowKeyDown(event, index)
              }}
              className="relative grid grid-cols-[1.5rem_minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1.5 pb-3 last:pb-0"
            >
              {index < steps.length - 1 ? (
                <span
                  aria-hidden="true"
                  className="absolute top-8 bottom-0 left-[0.6rem] w-px bg-rule-strong"
                />
              ) : null}
              <span
                aria-hidden="true"
                className="font-mono text-2xs font-medium text-text-muted"
              >
                {stepNumber(index)}
              </span>
              <span data-step-event className="contents">
                <EventPicker
                  projectId={projectId}
                  label={`Step ${String(index + 1)} event`}
                  value={step}
                  onChange={(ref) => {
                    onChange(
                      steps.map((item, i) =>
                        i === index ? withRef(item, ref) : item,
                      ),
                    )
                  }}
                />
              </span>
              <span className="flex">
                <Button
                  variant="ghost"
                  size="icon-xs"
                  data-step-control="up"
                  aria-label={`Move step ${String(index + 1)} up`}
                  title="Move up (Alt+↑)"
                  disabled={index === 0}
                  onClick={() => {
                    move(index, index - 1, '[data-step-control="up"]')
                  }}
                >
                  <ArrowUpIcon />
                </Button>
                <Button
                  variant="ghost"
                  size="icon-xs"
                  data-step-control="down"
                  aria-label={`Move step ${String(index + 1)} down`}
                  title="Move down (Alt+↓)"
                  disabled={index === steps.length - 1}
                  onClick={() => {
                    move(index, index + 1, '[data-step-control="down"]')
                  }}
                >
                  <ArrowDownIcon />
                </Button>
                <Button
                  variant="ghost"
                  size="icon-xs"
                  aria-label={`Remove step ${String(index + 1)}`}
                  title="Remove step"
                  onClick={() => {
                    onChange(steps.filter((_, i) => i !== index))
                    setAnnouncement(
                      `Removed step ${String(index + 1)}, ${refLabel(step, definedNames)}`,
                    )
                  }}
                >
                  <XIcon />
                </Button>
              </span>
              <FilterBar
                className="col-start-2"
                projectId={projectId}
                event={rawEventOf(step)}
                scope={`step ${String(index + 1)}`}
                addLabel="Filter"
                filters={step.filters ?? []}
                onChange={(filters) => {
                  update(index, { filters })
                }}
              />
            </li>
          ))}
        </ol>
      ) : null}
      {steps.length < MAX_STEPS ? (
        <EventPicker
          projectId={projectId}
          label={`Step ${String(steps.length + 1)} event`}
          value={null}
          className={
            steps.length < MIN_STEPS
              ? undefined
              : "h-7 w-auto justify-self-start border-dashed border-rule-strong bg-transparent text-xs text-text-muted"
          }
          onChange={(ref) => {
            onChange([...steps, ref])
          }}
        >
          {steps.length < MIN_STEPS ? (
            <span className="text-text-subtle">
              Choose step {steps.length + 1}
            </span>
          ) : (
            <>
              <PlusIcon aria-hidden="true" className="size-3" />
              Add step
            </>
          )}
        </EventPicker>
      ) : (
        <p className="text-xs text-text-muted">Up to {MAX_STEPS} steps.</p>
      )}
      <p role="status" className="sr-only">
        {announcement}
      </p>
    </div>
  )
}
