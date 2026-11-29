import { SegmentedControl } from "@/components/segmented-control"
import type { ReplayEvent } from "@/lib/api/replays"
import { cn } from "@/lib/utils"
import { useEffect, useMemo, useRef, useState } from "react"
import { formatPlayhead } from "./timeline"

export const EVENT_FILTERS = ["all", "screens", "taps", "custom"] as const
export type EventFilter = (typeof EVENT_FILTERS)[number]

const FILTER_OPTIONS = [
  { value: "all", label: "All" },
  { value: "screens", label: "Screens" },
  { value: "taps", label: "Taps" },
  { value: "custom", label: "Custom", title: "Tracked events and errors" },
] as const

export function matchesFilter(event: ReplayEvent, filter: EventFilter) {
  switch (filter) {
    case "all":
      return true
    case "screens":
      return event.type === "screen"
    case "taps":
      return event.type === "autocapture"
    case "custom":
      return event.type !== "screen" && event.type !== "autocapture"
  }
}

const KIND_CLASS: Record<string, string> = {
  screen: "bg-ev-screen-tint text-ev-screen",
  autocapture: "bg-ev-autocapture-tint text-ev-autocapture",
  track: "bg-ev-track-tint text-ev-track",
  identify: "bg-ev-identify-tint text-ev-identify",
  alias: "bg-ev-alias-tint text-ev-alias",
  network_error: "bg-ev-network-error-tint text-ev-network-error",
}

/**
 * The session's events beside the player. The row at the playhead is
 * marked and kept in view while playing; choosing a row seeks to it.
 */
export function ReplayEvents({
  events,
  startMs,
  position,
  playing,
  truncated,
  onSeek,
}: {
  events: readonly ReplayEvent[]
  startMs: number
  position: number
  playing: boolean
  truncated: boolean
  onSeek: (position: number) => void
}) {
  const [filter, setFilter] = useState<EventFilter>("all")
  const rows = useMemo(
    () =>
      events
        .filter((event) => matchesFilter(event, filter))
        .map((event) => ({ event, t: Date.parse(event.timestamp) })),
    [events, filter],
  )
  let current = -1
  for (let i = 0; i < rows.length; i += 1) {
    if ((rows[i]?.t ?? Infinity) <= position) current = i
    else break
  }
  const list = useRef<HTMLOListElement>(null)
  useEffect(() => {
    if (!playing || current < 0) return
    list.current
      ?.querySelector(`[data-row="${String(current)}"]`)
      ?.scrollIntoView({ block: "nearest" })
  }, [current, playing])

  return (
    <section
      aria-labelledby="replay-events-title"
      className="flex min-h-0 flex-col border-rule-strong max-lg:border-t lg:w-80 lg:border-l"
    >
      <div className="flex items-center justify-between gap-2 border-b border-rule px-4 py-2">
        <h2 id="replay-events-title" className="text-sm font-semibold">
          Events
        </h2>
        <SegmentedControl
          label="Show events"
          value={filter}
          options={FILTER_OPTIONS}
          onChange={setFilter}
        />
      </div>
      {rows.length === 0 ? (
        <p className="px-4 py-3 text-xs text-text-muted">
          No events of this kind in the session.
        </p>
      ) : (
        <ol ref={list} className="min-h-0 flex-1 overflow-auto max-lg:max-h-72">
          {rows.map(({ event, t }, index) => (
            <li key={event.event_id} data-row={index}>
              <button
                type="button"
                aria-current={index === current ? "true" : undefined}
                onClick={() => {
                  onSeek(t)
                }}
                className={cn(
                  "grid w-full cursor-pointer grid-cols-[2.75rem_minmax(0,1fr)] items-baseline gap-x-2 px-4 py-1.5 text-left shadow-[inset_0_-1px_0_var(--rule)]",
                  "transition-colors duration-(--duration-fast) hover:bg-surface-hover focus-visible:-outline-offset-2",
                  "aria-[current=true]:bg-selection",
                  t > position && "text-text-muted",
                )}
              >
                <span className="font-mono text-2xs text-text-subtle tabular-nums">
                  {formatPlayhead(t - startMs)}
                </span>
                <span className="min-w-0">
                  <span className="flex items-center gap-1.5">
                    <span
                      className={cn(
                        "rounded-xs px-1 font-mono text-2xs",
                        KIND_CLASS[event.type] ??
                          "bg-surface-sunken text-text-muted",
                      )}
                    >
                      {event.type === "autocapture" ? "tap" : event.type}
                    </span>
                    <span className="truncate font-mono text-xs">
                      {event.event}
                    </span>
                    {event.rage ? (
                      <span className="rounded-xs bg-danger-tint px-1 text-2xs text-danger">
                        rage
                      </span>
                    ) : null}
                    {event.dead ? (
                      <span className="rounded-xs bg-warning-tint px-1 text-2xs text-warning">
                        dead
                      </span>
                    ) : null}
                  </span>
                  {event.screen_name && event.screen_name !== event.event ? (
                    <span className="block truncate text-2xs text-text-subtle">
                      {event.screen_name}
                    </span>
                  ) : null}
                </span>
              </button>
            </li>
          ))}
        </ol>
      )}
      {truncated ? (
        <p className="border-t border-rule px-4 py-2 text-2xs text-text-muted">
          Showing the first 2,000 events of this session.
        </p>
      ) : null}
    </section>
  )
}
