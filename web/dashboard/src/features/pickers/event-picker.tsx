import { EventTypeSwatch } from "@/features/live/event-type"
import { formatCompact } from "@/features/analysis/format"
import { useDebouncedValue } from "@/hooks/use-debounced-value"
import { fetchEventNames, type EventName } from "@/lib/api/analysis"
import {
  definedEventsQueryKey,
  fetchDefinedEvents,
} from "@/lib/api/defined-events"
import { EVENT_TYPES, type EventType } from "@/lib/api/schemas"
import { cn } from "@/lib/utils"
import { keepPreviousData, useQuery } from "@tanstack/react-query"
import { useMemo, useState, type ReactNode } from "react"
import { ComboboxList, PickerPopover, type ComboOption } from "./combobox"
import { isDefinedRef, refKey, refLabel, type EventRef } from "./event-ref"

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

export const DEFINED_GROUP_LABEL = "Defined events"

/** The mark for defined events: a hollow ink ring (rules over taps). */
export function DefinedSwatch({ className }: { className?: string }) {
  return (
    <i
      aria-hidden="true"
      className={cn(
        "inline-block size-2 shrink-0 rounded-full border-[1.5px] border-text",
        className,
      )}
    />
  )
}

const isDefinedName = (name: EventName) =>
  name.kind === "defined" && typeof name.defined_event_id === "string"

const refOfName = (name: EventName): EventRef =>
  isDefinedName(name)
    ? { defined: name.defined_event_id ?? "" }
    : { event: name.event }

/**
 * Defined events first, then the API's names grouped by kind (in the Live
 * order), keeping their ranking inside each group.
 */
export function eventOptions(
  names: readonly EventName[],
): ComboOption<EventRef>[] {
  const order = (name: EventName) => {
    if (isDefinedName(name)) return -1
    const index = EVENT_TYPES.indexOf(name.type as EventType)
    return index === -1 ? EVENT_TYPES.length : index
  }
  return [...names]
    .map((name, rank) => ({ name, rank }))
    .sort((a, b) => order(a.name) - order(b.name) || a.rank - b.rank)
    .map(({ name }) => {
      const defined = isDefinedName(name)
      const type = !defined && isEventType(name.type) ? name.type : null
      const count = name.count_30d
      const ref = refOfName(name)
      let group = type ? GROUP_LABELS[type] : "Other"
      let leading: ReactNode = type ? <EventTypeSwatch type={type} /> : null
      if (defined) {
        group = DEFINED_GROUP_LABEL
        leading = <DefinedSwatch />
      }
      return {
        id: refKey(ref),
        value: ref,
        label: name.event,
        group,
        leading,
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

/** Maps defined event IDs to names, from the cached defined-events list. */
export function useDefinedEventNames(
  projectId: string,
): ReadonlyMap<string, string> | undefined {
  const list = useQuery({
    queryKey: definedEventsQueryKey(projectId),
    queryFn: ({ signal }) => fetchDefinedEvents(projectId, { signal }),
    staleTime: 60_000,
  })
  return useMemo(
    () =>
      list.data
        ? new Map(list.data.map((defined) => [defined.id, defined.name]))
        : undefined,
    [list.data],
  )
}

/** The display name of a reference; loads defined event names when needed. */
export function useRefLabel(projectId: string, ref: EventRef | null): string {
  const names = useDefinedEventNames(projectId)
  return ref ? refLabel(ref, names) : ""
}

/** Picks a stored event name or a defined event, searched on the server. */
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
  value: EventRef | null
  onChange: (event: EventRef) => void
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
  const valueLabel = useRefLabel(projectId, value)

  return (
    <PickerPopover
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) setQuery("")
      }}
      triggerLabel={`${label}: ${value ? valueLabel : "none chosen"}`}
      className={className}
      content={
        <ComboboxList
          label={`Search ${label.toLowerCase()}`}
          placeholder="Search events"
          options={options}
          query={query}
          onQueryChange={setQuery}
          selectedId={value ? refKey(value) : null}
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
        <>
          {value && isDefinedRef(value) ? <DefinedSwatch /> : null}
          <span
            className={cn(
              "truncate",
              value ? "font-mono text-xs font-medium" : "text-text-subtle",
            )}
          >
            {value ? valueLabel : placeholder}
          </span>
        </>
      )}
    </PickerPopover>
  )
}
