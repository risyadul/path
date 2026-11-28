import { EventTypeSwatch } from "@/features/live/event-type"
import { formatCompact } from "@/features/analysis/format"
import { useDebouncedValue } from "@/hooks/use-debounced-value"
import { fetchEventNames, type EventName } from "@/lib/api/analysis"
import { EVENT_TYPES, type EventType } from "@/lib/api/schemas"
import { cn } from "@/lib/utils"
import { keepPreviousData, useQuery } from "@tanstack/react-query"
import { useMemo, useState, type ReactNode } from "react"
import { ComboboxList, PickerPopover, type ComboOption } from "./combobox"

const SEARCH_DEBOUNCE_MS = 150

const isEventType = (type: unknown): type is EventType =>
  EVENT_TYPES.includes(type as EventType)

const GROUP_LABELS: Record<EventType, string> = {
  track: "Tracked events",
  screen: "Screens",
  autocapture: "Taps",
  identify: "Identify",
  alias: "Alias",
  network_error: "Network errors",
}

/** Groups the API's names by kind (in the Live order) and keeps their ranking inside each group. */
export function eventOptions(
  names: readonly EventName[],
): ComboOption<string>[] {
  const order = (name: EventName) => {
    const index = EVENT_TYPES.indexOf(name.type as EventType)
    return index === -1 ? EVENT_TYPES.length : index
  }
  return [...names]
    .map((name, rank) => ({ name, rank }))
    .sort((a, b) => order(a.name) - order(b.name) || a.rank - b.rank)
    .map(({ name }) => {
      const type = isEventType(name.type) ? name.type : null
      const count = name.count_30d
      return {
        id: name.event,
        value: name.event,
        label: name.event,
        group: type ? GROUP_LABELS[type] : "Other",
        leading: type ? <EventTypeSwatch type={type} /> : null,
        trailing:
          count === null || count === undefined ? null : (
            <span
              title={`${count.toLocaleString("en-US")} in the last 30 days`}
            >
              {formatCompact(count)}
            </span>
          ),
      }
    })
}

export function useEventNames(
  projectId: string,
  search: string,
  enabled: boolean,
) {
  const debounced = useDebouncedValue(search.trim(), SEARCH_DEBOUNCE_MS)
  return useQuery({
    queryKey: ["event-names", projectId, debounced],
    queryFn: ({ signal }) =>
      fetchEventNames(projectId, { search: debounced, signal }),
    enabled,
    staleTime: 60_000,
    placeholderData: keepPreviousData,
  })
}

/** Picks an event name from the project's catalogue, searched on the server. */
export function EventPicker({
  projectId,
  value,
  onChange,
  label,
  placeholder = "Choose an event",
  className,
  children,
}: {
  projectId: string
  value: string | null
  onChange: (event: string) => void
  /** What the event is for, for example "Series A event". */
  label: string
  placeholder?: string
  className?: string
  /** Replaces the default trigger content. */
  children?: ReactNode
}) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState("")
  const names = useEventNames(projectId, query, open)
  const options = useMemo(() => eventOptions(names.data ?? []), [names.data])

  return (
    <PickerPopover
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) setQuery("")
      }}
      triggerLabel={`${label}: ${value ?? "none chosen"}`}
      className={className}
      content={
        <ComboboxList
          label={`Search ${label.toLowerCase()}`}
          placeholder="Search events"
          options={options}
          query={query}
          onQueryChange={setQuery}
          selectedId={value}
          loading={names.isPending}
          error={names.isError}
          emptyText="No events match. Events appear here once an app sends them."
          onSelect={(event) => {
            onChange(event)
            setOpen(false)
            setQuery("")
          }}
        />
      }
    >
      {children ?? (
        <span
          className={cn(
            "truncate",
            value ? "font-mono text-xs font-medium" : "text-text-subtle",
          )}
        >
          {value ?? placeholder}
        </span>
      )}
    </PickerPopover>
  )
}
