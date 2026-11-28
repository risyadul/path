import { SegmentedControl } from "@/components/segmented-control"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover"
import type { Filter, Granularity } from "@/lib/api/analysis"
import { cn } from "@/lib/utils"
import { CalendarIcon, GitCompareArrowsIcon } from "lucide-react"
import { useId, useState, type SubmitEvent } from "react"
import {
  effectiveGranularity,
  formatRange,
  hourlyAllowed,
  MAX_HOURLY_DAYS,
  previousPeriod,
  RANGE_LABELS,
  resolveRange,
  type DateRange,
} from "./date-range"
import { FilterBar } from "./filter-bar"
import {
  DEFAULT_RANGE,
  RANGE_PRESETS,
  type RangePreset,
  type SharedQuery,
} from "./query-search"

const GRANULARITY_LABELS: Record<Granularity, string> = {
  hour: "Hour",
  day: "Day",
  week: "Week",
}

function CustomRange({
  range,
  active,
  onApply,
}: {
  range: DateRange
  active: boolean
  onApply: (range: DateRange) => void
}) {
  const id = useId()
  const [open, setOpen] = useState(false)
  const [from, setFrom] = useState(range.from)
  const [to, setTo] = useState(range.to)
  const invalid = from === "" || to === "" || from > to

  const submit = (event: SubmitEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (invalid) return
    onApply({ from, to })
    setOpen(false)
  }

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        if (next) {
          setFrom(range.from)
          setTo(range.to)
        }
        setOpen(next)
      }}
    >
      <PopoverTrigger
        aria-label={
          active
            ? `Custom range, ${formatRange(range)}. Change dates`
            : "Custom range"
        }
        className={cn(
          "inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-sm border border-rule-strong px-2 text-xs text-text-muted transition-colors duration-(--duration-fast) ease-out hover:border-border hover:text-text data-[state=open]:border-border",
          active &&
            "border-border bg-surface-raised font-medium text-text shadow-[inset_0_0_0_1px_var(--border)]",
        )}
      >
        <CalendarIcon aria-hidden="true" className="size-3.5" />
        {active ? formatRange(range) : "Custom"}
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72">
        <form
          onSubmit={submit}
          aria-label="Custom date range"
          className="grid gap-3"
        >
          <div className="grid grid-cols-2 gap-2">
            <div className="grid gap-1">
              <label htmlFor={`${id}-from`} className="caps">
                From
              </label>
              <Input
                id={`${id}-from`}
                type="date"
                required
                value={from}
                max={to || undefined}
                onChange={(event) => {
                  setFrom(event.target.value)
                }}
                className="font-mono text-xs md:text-xs"
              />
            </div>
            <div className="grid gap-1">
              <label htmlFor={`${id}-to`} className="caps">
                To
              </label>
              <Input
                id={`${id}-to`}
                type="date"
                required
                value={to}
                min={from || undefined}
                onChange={(event) => {
                  setTo(event.target.value)
                }}
                className="font-mono text-xs md:text-xs"
              />
            </div>
          </div>
          <p className="text-xs text-text-muted">
            Both days are included. Dates are in UTC.
          </p>
          <div className="flex justify-end gap-2">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => {
                setOpen(false)
              }}
            >
              Cancel
            </Button>
            <Button type="submit" size="sm" disabled={invalid}>
              Apply
            </Button>
          </div>
        </form>
      </PopoverContent>
    </Popover>
  )
}

/**
 * The query bar shared by Insights, Funnels and Retention: date range
 * (presets or custom), granularity, compare and global filters. It only
 * reports changes; the screen writes them to the URL.
 */
export function QueryBar({
  projectId,
  query,
  today,
  onChange,
  granularity: showGranularity = false,
  compare: showCompare = false,
  rangeLabel = "Date range",
}: {
  projectId: string
  query: SharedQuery
  today: string
  onChange: (patch: Partial<SharedQuery>) => void
  granularity?: boolean
  compare?: boolean
  rangeLabel?: string
}) {
  const range = resolveRange(query, today)
  const custom = query.from !== undefined && query.to !== undefined
  const preset: RangePreset | null = custom
    ? null
    : (query.range ?? DEFAULT_RANGE)
  const granularity = effectiveGranularity(query, range)
  const filters: readonly Filter[] = query.filters ?? []

  return (
    <div
      role="group"
      aria-label="Query"
      className="grid gap-2 border-b border-rule-strong px-6 pb-3"
    >
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <div className="flex flex-wrap items-center gap-1.5">
          <SegmentedControl
            label={rangeLabel}
            value={preset}
            options={RANGE_PRESETS.map((value) => ({
              value,
              label: RANGE_LABELS[value].short,
              title: RANGE_LABELS[value].long,
            }))}
            onChange={(value) => {
              onChange({ range: value, from: undefined, to: undefined })
            }}
          />
          <CustomRange
            range={range}
            active={custom}
            onApply={({ from, to }) => {
              onChange({ range: undefined, from, to })
            }}
          />
        </div>
        {!custom ? (
          <p className="font-mono text-xs text-text-muted">
            <span className="sr-only">Showing </span>
            {formatRange(range)}
          </p>
        ) : null}
        {showGranularity ? (
          <div className="flex items-center gap-2">
            <span className="caps" aria-hidden="true">
              By
            </span>
            <SegmentedControl
              label="Group by"
              value={granularity}
              options={(["hour", "day", "week"] as const).map((value) => ({
                value,
                label: GRANULARITY_LABELS[value],
                disabled: value === "hour" && !hourlyAllowed(range),
                disabledReason:
                  value === "hour"
                    ? `hourly is available for ranges up to ${String(MAX_HOURLY_DAYS)} days`
                    : undefined,
              }))}
              onChange={(value) => {
                onChange({ granularity: value })
              }}
            />
          </div>
        ) : null}
        {showCompare ? (
          <Button
            variant="outline"
            size="sm"
            aria-pressed={query.compare === true}
            title={`Compare with ${formatRange(previousPeriod(range))}`}
            onClick={() => {
              onChange({ compare: query.compare === true ? undefined : true })
            }}
            className="aria-pressed:border-text aria-pressed:bg-surface-hover aria-pressed:text-text"
          >
            <GitCompareArrowsIcon aria-hidden="true" />
            Compare to previous period
          </Button>
        ) : null}
      </div>
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span className="caps w-12" aria-hidden="true">
          Where
        </span>
        <FilterBar
          projectId={projectId}
          filters={filters}
          scope="every event in this report"
          onChange={(next) => {
            onChange({ filters: next.length > 0 ? next : undefined })
          }}
        />
      </div>
    </div>
  )
}
