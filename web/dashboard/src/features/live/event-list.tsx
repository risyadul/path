import type { PathEvent } from "@/lib/api/schemas"
import { cn } from "@/lib/utils"
import { useVirtualizer } from "@tanstack/react-virtual"
import { ArrowUpIcon, ChevronRightIcon } from "lucide-react"
import {
  memo,
  useCallback,
  useLayoutEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from "react"
import { EventDetail } from "./event-detail"
import { EventTypeTag } from "./event-type"
import {
  formatClock,
  formatCount,
  joinReported,
  MISSING,
  shortId,
} from "./format"

/** "5.2.0 · Android 15", leaving out what the SDK did not report. */
function appSummary({ context }: PathEvent): string {
  const os = joinReported([context.os.name, context.os.version])
  return joinReported([context.app.version, os === MISSING ? null : os], " · ")
}

/** Collapsed row height in px; rows draw their rule inside this height. */
export const ROW_HEIGHT = 32
const AT_TOP_PX = 4

export const ROW_GRID =
  "grid items-center gap-x-2 pr-4 pl-2 grid-cols-[1.25rem_5.5rem_5.5rem_minmax(0,1fr)_2rem] lg:gap-x-3 lg:pr-6 lg:pl-4 lg:grid-cols-[1.75rem_6.75rem_7.5rem_minmax(11rem,1.5fr)_minmax(8rem,1fr)_minmax(8rem,1fr)_minmax(9rem,0.9fr)_3.5rem]"

/** The same grid without the User column, for one person's own activity. */
export const ROW_GRID_WITHOUT_USER =
  "grid items-center gap-x-2 pr-4 pl-2 grid-cols-[1.25rem_5.5rem_5.5rem_minmax(0,1fr)_2rem] lg:gap-x-3 lg:pr-6 lg:pl-4 lg:grid-cols-[1.75rem_6.75rem_7.5rem_minmax(11rem,1.5fr)_minmax(8rem,1fr)_minmax(9rem,0.9fr)_3.5rem]"

const gridFor = (showUser: boolean) =>
  showUser ? ROW_GRID : ROW_GRID_WITHOUT_USER

const wideOnly = "max-lg:hidden"

export function EventListHeader({ showUser = true }: { showUser?: boolean }) {
  return (
    <div
      aria-hidden="true"
      className={cn(
        gridFor(showUser),
        "caps h-8 shrink-0 border-b border-rule",
      )}
    >
      <span />
      <span>Time</span>
      <span>Type</span>
      <span>Event</span>
      <span className={wideOnly}>Screen</span>
      {showUser ? <span className={wideOnly}>User</span> : null}
      <span className={wideOnly}>App · OS</span>
      <span className="text-right">Props</span>
    </div>
  )
}

const EventRow = memo(function EventRow({
  event,
  index,
  expanded,
  fresh,
  showUser,
  onToggle,
  onKeyDown,
}: {
  event: PathEvent
  index: number
  expanded: boolean
  fresh: boolean
  showUser: boolean
  onToggle: (id: string) => void
  onKeyDown: (event: KeyboardEvent<HTMLButtonElement>) => void
}) {
  const { time, millis } = formatClock(event.timestamp)
  const propertyCount = Object.keys(event.properties).length
  const detailId = `event-${event.event_id}`

  return (
    <>
      <button
        type="button"
        data-row-index={index}
        aria-expanded={expanded}
        aria-controls={expanded ? detailId : undefined}
        onClick={() => {
          onToggle(event.event_id)
        }}
        onKeyDown={onKeyDown}
        className={cn(
          gridFor(showUser),
          "relative h-8 w-full cursor-pointer text-left shadow-[inset_0_-1px_0_var(--rule)] transition-colors duration-(--duration-fast) ease-out hover:bg-surface-hover focus-visible:-outline-offset-2",
          expanded && "bg-surface-sunken",
          "[&>span]:min-w-0 [&>span]:truncate",
        )}
      >
        {fresh ? (
          <span
            aria-hidden="true"
            className="animate-fresh pointer-events-none absolute! inset-0 bg-selection"
          />
        ) : null}
        <ChevronRightIcon
          aria-hidden="true"
          className={cn(
            "size-3.5 justify-self-center text-text-muted transition-transform duration-(--duration-base) ease-out",
            expanded && "rotate-90 text-text",
          )}
        />
        <span className="font-mono text-xs text-text-muted">
          <span className="text-text">{time}</span>.{millis}
        </span>
        <span>
          <EventTypeTag type={event.type} />
        </span>
        <span className="font-mono font-medium">{event.event}</span>
        <span className={cn(wideOnly, "text-text-muted")}>
          {event.screen.name ?? MISSING}
        </span>
        {showUser ? (
          <span className={wideOnly}>
            {event.user_id ?? (
              <span className="font-mono text-xs text-text-subtle">
                anon {shortId(event.anonymous_id)}
              </span>
            )}
          </span>
        ) : null}
        <span className={cn(wideOnly, "text-text-muted")}>
          {appSummary(event)}
        </span>
        <span className="text-right font-mono text-xs text-text-muted">
          <span className="sr-only">Properties: </span>
          {propertyCount === 0 ? "–" : formatCount(propertyCount)}
        </span>
      </button>
      {expanded ? (
        <div id={detailId} role="region" aria-label={`${event.event} details`}>
          <EventDetail event={event} />
        </div>
      ) : null}
    </>
  )
})

function leadingFreshCount(
  events: readonly PathEvent[],
  previousFirst: string,
  fresh: ReadonlySet<string>,
): number {
  const index = events.findIndex(({ event_id }) => event_id === previousFirst)
  if (index <= 0) return 0
  // Only a pure prepend of new events shifts the list (not a filter change).
  for (let i = 0; i < index; i += 1) {
    const event = events[i]
    if (!event || !fresh.has(event.event_id)) return 0
  }
  return index
}

export function EventList({
  events,
  fresh,
  footer,
  showUser = true,
}: {
  events: readonly PathEvent[]
  fresh: ReadonlySet<string>
  /** Hide the User column when every row belongs to the same person. */
  showUser?: boolean
  /** Rendered after the rows inside the scroller, for "load older" controls. */
  footer?: ReactNode
}) {
  const scrollRef = useRef<HTMLDivElement>(null)
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set())
  const [unseen, setUnseen] = useState(0)
  const previousFirst = useRef<string | undefined>(undefined)

  const virtualizer = useVirtualizer({
    count: events.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => ROW_HEIGHT,
    getItemKey: (index) => events[index]?.event_id ?? index,
    overscan: 12,
  })

  // New events arrive at the top. When the reader has scrolled down, keep the
  // rows they are looking at in place and count what arrived above them.
  useLayoutEffect(() => {
    const element = scrollRef.current
    const before = previousFirst.current
    previousFirst.current = events[0]?.event_id
    if (!element || !before) return
    const added = leadingFreshCount(events, before, fresh)
    if (added === 0 || element.scrollTop <= AT_TOP_PX) return
    element.scrollTop += added * ROW_HEIGHT
    setUnseen((count) => count + added)
  }, [events, fresh])

  const onToggle = useCallback((id: string) => {
    setExpanded((current) => {
      const next = new Set(current)
      if (!next.delete(id)) next.add(id)
      return next
    })
  }, [])

  const focusRow = (index: number) => {
    const target = Math.max(0, Math.min(events.length - 1, index))
    virtualizer.scrollToIndex(target, { align: "auto" })
    requestAnimationFrame(() => {
      scrollRef.current
        ?.querySelector<HTMLElement>(`[data-row-index="${String(target)}"]`)
        ?.focus()
    })
  }

  const moveFocus = (event: KeyboardEvent<HTMLButtonElement>) => {
    const index = Number(event.currentTarget.dataset.rowIndex)
    const moves: Partial<Record<string, number>> = {
      ArrowDown: index + 1,
      ArrowUp: index - 1,
      Home: 0,
      End: events.length - 1,
    }
    const next = moves[event.key]
    if (next === undefined) return
    event.preventDefault()
    focusRow(next)
  }

  // Rows are memoised; hand them a stable callback that runs the latest handler.
  const moveFocusRef = useRef(moveFocus)
  useLayoutEffect(() => {
    moveFocusRef.current = moveFocus
  })
  const onRowKeyDown = useCallback(
    (event: KeyboardEvent<HTMLButtonElement>) => {
      moveFocusRef.current(event)
    },
    [],
  )

  const scrollToTop = () => {
    const smooth = !window.matchMedia("(prefers-reduced-motion: reduce)")
      .matches
    scrollRef.current?.scrollTo({
      top: 0,
      behavior: smooth ? "smooth" : "auto",
    })
    setUnseen(0)
  }

  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      <EventListHeader showUser={showUser} />
      {unseen > 0 ? (
        <button
          type="button"
          onClick={scrollToTop}
          className="absolute top-10 left-1/2 z-10 inline-flex h-7 -translate-x-1/2 cursor-pointer items-center gap-2 rounded-full bg-accent px-3 text-xs font-medium text-accent-foreground shadow-overlay transition-transform duration-(--duration-base) ease-out hover:-translate-y-px motion-safe:animate-in motion-safe:fade-in-0 motion-safe:slide-in-from-top-1"
        >
          <ArrowUpIcon aria-hidden="true" className="size-3" />
          {formatCount(unseen)} new {unseen === 1 ? "event" : "events"}
        </button>
      ) : null}
      <div
        ref={scrollRef}
        data-testid="event-scroller"
        className="min-h-0 flex-1 overflow-auto overscroll-contain"
        onScroll={(event) => {
          if (event.currentTarget.scrollTop <= AT_TOP_PX) setUnseen(0)
        }}
      >
        <ul
          aria-label="Events, newest first"
          className="relative"
          style={{ height: virtualizer.getTotalSize() }}
        >
          {virtualizer.getVirtualItems().map((item) => {
            const event = events[item.index]
            if (!event) return null
            return (
              <li
                key={item.key}
                data-index={item.index}
                ref={virtualizer.measureElement}
                className="absolute inset-x-0 top-0"
                style={{ transform: `translateY(${String(item.start)}px)` }}
              >
                <EventRow
                  event={event}
                  index={item.index}
                  expanded={expanded.has(event.event_id)}
                  fresh={fresh.has(event.event_id)}
                  showUser={showUser}
                  onToggle={onToggle}
                  onKeyDown={onRowKeyDown}
                />
              </li>
            )
          })}
        </ul>
        {footer}
      </div>
    </div>
  )
}
