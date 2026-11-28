import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { ApiError } from "@/lib/api"
import { EVENT_TYPES, type EventType, type PathEvent } from "@/lib/api/schemas"
import { cn } from "@/lib/utils"
import {
  PauseIcon,
  PlayIcon,
  SearchIcon,
  TriangleAlertIcon,
  WifiOffIcon,
} from "lucide-react"
import { useEffect, useMemo, useRef, useState } from "react"
import { LiveEmptyState } from "./empty-state"
import { EventList, EventListHeader } from "./event-list"
import {
  EVENT_TYPE_LABELS,
  EventTypeSwatch,
  eventTypeStyle,
} from "./event-type"
import { formatAgo, formatClock, formatCount } from "./format"
import { formatTypes, parseTypes, type LiveSearch } from "./live-search"
import { LIVE_EVENT_CAP } from "./merge-events"
import { useLiveStream } from "./use-live-stream"

type LiveScreenProps = {
  projectId: string
  search: LiveSearch
  onSearchChange: (search: LiveSearch) => void
}

export function filterEvents(
  events: readonly PathEvent[],
  types: readonly EventType[],
  query: string,
): readonly PathEvent[] {
  const needle = query.trim().toLowerCase()
  if (types.length === 0 && needle === "") return events
  const allowed = new Set(types)
  return events.filter(
    (event) =>
      (allowed.size === 0 || allowed.has(event.type)) &&
      (needle === "" || event.event.toLowerCase().includes(needle)),
  )
}

export function LiveScreen({
  projectId,
  search,
  onSearchChange,
}: LiveScreenProps) {
  const [paused, setPaused] = useState(false)
  const stream = useLiveStream(projectId, { paused })
  const types = useMemo(() => parseTypes(search.type), [search.type])
  const query = search.q ?? ""

  const visible = useMemo(
    () => filterEvents(stream.events, types, query),
    [stream.events, types, query],
  )
  const counts = useMemo(() => {
    const result = new Map<EventType, number>()
    for (const { type } of stream.events) {
      result.set(type, (result.get(type) ?? 0) + 1)
    }
    return result
  }, [stream.events])

  const filtered = types.length > 0 || query.trim() !== ""
  const failing = stream.error !== null || !stream.online

  const toggleType = (type: EventType) => {
    const next = new Set(types)
    if (!next.delete(type)) next.add(type)
    onSearchChange({ ...search, type: formatTypes(next) })
  }

  const clearFilters = () => {
    onSearchChange({ q: undefined, type: undefined })
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="flex flex-wrap items-end justify-between gap-4 px-6 pt-6 pb-4">
        <div>
          <h1>Live events</h1>
          <p className="mt-1 text-text-muted">
            Everything your apps sent in the last 24 hours, newest first.
          </p>
        </div>
        <div className="flex items-center gap-3">
          <StreamStatus
            paused={paused}
            failing={failing}
            online={stream.online}
            hasLoaded={stream.hasLoaded}
            lastUpdatedAt={stream.lastUpdatedAt}
          />
          <Button
            variant="outline"
            aria-pressed={paused}
            onClick={() => {
              setPaused((value) => !value)
            }}
          >
            {paused ? (
              <PlayIcon aria-hidden="true" />
            ) : (
              <PauseIcon aria-hidden="true" />
            )}
            {paused ? "Resume" : "Pause"}
          </Button>
        </div>
      </header>

      {stream.hasLoaded && stream.events.length === 0 && !filtered ? null : (
        <Toolbar
          query={query}
          types={types}
          counts={counts}
          filtered={filtered}
          onQueryChange={(q) => {
            onSearchChange({ ...search, q: q === "" ? undefined : q })
          }}
          onToggleType={toggleType}
          onClear={clearFilters}
        />
      )}

      {failing ? (
        <ProblemBanner
          online={stream.online}
          error={stream.error}
          onRetry={stream.retryNow}
        />
      ) : null}

      <LiveContent
        hasLoaded={stream.hasLoaded}
        failing={failing}
        total={stream.events.length}
        visible={visible}
        fresh={stream.fresh}
        onClearFilters={clearFilters}
      />

      {stream.hasLoaded && stream.events.length > 0 ? (
        <footer className="flex justify-between gap-4 border-t border-rule-strong px-6 py-2 text-xs text-text-muted">
          <span>
            {filtered
              ? `${formatCount(visible.length)} of ${formatCount(stream.events.length)} events match`
              : `${formatCount(stream.events.length)} events`}
          </span>
          <span className="font-mono">
            {stream.events.length >= LIVE_EVENT_CAP
              ? `Newest ${formatCount(LIVE_EVENT_CAP)} kept · `
              : ""}
            oldest {formatClock(stream.events.at(-1)?.timestamp ?? "").time}
          </span>
        </footer>
      ) : null}
    </div>
  )
}

function LiveContent({
  hasLoaded,
  failing,
  total,
  visible,
  fresh,
  onClearFilters,
}: {
  hasLoaded: boolean
  failing: boolean
  total: number
  visible: readonly PathEvent[]
  fresh: ReadonlySet<string>
  onClearFilters: () => void
}) {
  if (!hasLoaded) return <LoadingState failing={failing} />
  if (total === 0) return <LiveEmptyState />
  if (visible.length === 0) return <NoMatches onClear={onClearFilters} />
  return <EventList events={visible} fresh={fresh} />
}

function StreamStatus({
  paused,
  failing,
  online,
  hasLoaded,
  lastUpdatedAt,
}: {
  paused: boolean
  failing: boolean
  online: boolean
  hasLoaded: boolean
  lastUpdatedAt: number | null
}) {
  const now = useNow(1_000)
  const ago = lastUpdatedAt === null ? null : formatAgo(now - lastUpdatedAt)

  let tone: "live" | "warning" | "danger" | "idle" = "live"
  let label = "Streaming"
  let detail = ago ? `updated ${ago}` : null
  if (!online) {
    tone = "danger"
    label = "Offline"
    detail = ago ? `last update ${ago}` : null
  } else if (failing) {
    tone = "danger"
    label = "Reconnecting"
    detail = ago ? `last update ${ago}` : null
  } else if (paused) {
    tone = "warning"
    label = "Paused"
    detail = "new events are not loading"
  } else if (!hasLoaded) {
    tone = "idle"
    label = "Connecting"
    detail = null
  }

  return (
    <p className="flex items-center gap-2 text-xs text-text-muted">
      <span
        aria-hidden="true"
        className={cn(
          "size-1.5 rounded-full",
          tone === "live" && "animate-live-pulse bg-live",
          tone === "warning" && "bg-warning",
          tone === "danger" && "bg-danger",
          tone === "idle" && "bg-text-subtle",
        )}
      />
      <span role="status">
        <strong className="font-medium text-text">{label}</strong>
      </span>
      {detail ? <span>· {detail}</span> : null}
    </p>
  )
}

function useNow(intervalMs: number) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = setInterval(() => {
      setNow(Date.now())
    }, intervalMs)
    return () => {
      clearInterval(id)
    }
  }, [intervalMs])
  return now
}

function Toolbar({
  query,
  types,
  counts,
  filtered,
  onQueryChange,
  onToggleType,
  onClear,
}: {
  query: string
  types: readonly EventType[]
  counts: ReadonlyMap<EventType, number>
  filtered: boolean
  onQueryChange: (query: string) => void
  onToggleType: (type: EventType) => void
  onClear: () => void
}) {
  const inputRef = useRef<HTMLInputElement>(null)

  // "/" jumps to search unless the user is already typing somewhere.
  useEffect(() => {
    const onKeyDown = (event: globalThis.KeyboardEvent) => {
      if (event.key !== "/" || event.metaKey || event.ctrlKey || event.altKey) {
        return
      }
      const target = event.target
      if (
        target instanceof HTMLElement &&
        (target.isContentEditable ||
          ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName))
      ) {
        return
      }
      event.preventDefault()
      inputRef.current?.focus()
    }
    document.addEventListener("keydown", onKeyDown)
    return () => {
      document.removeEventListener("keydown", onKeyDown)
    }
  }, [])

  return (
    <div
      role="search"
      className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-rule-strong px-6 pb-3"
    >
      <div className="relative w-full sm:w-64">
        <SearchIcon
          aria-hidden="true"
          className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-text-muted"
        />
        <label htmlFor="live-search" className="sr-only">
          Search event names
        </label>
        <Input
          ref={inputRef}
          id="live-search"
          type="search"
          autoComplete="off"
          placeholder="Search event names"
          className="pr-8 pl-8"
          value={query}
          onChange={(event) => {
            onQueryChange(event.target.value)
          }}
          onKeyDown={(event) => {
            if (event.key === "Escape" && query !== "") {
              event.preventDefault()
              onQueryChange("")
            }
          }}
        />
        <kbd
          aria-hidden="true"
          className="absolute top-1/2 right-2 -translate-y-1/2 rounded-xs border border-rule-strong px-1 font-mono text-2xs leading-4 text-text-muted"
        >
          /
        </kbd>
      </div>
      <fieldset className="flex flex-wrap items-center gap-1">
        <legend className="caps float-left mr-2 leading-[1.625rem]">
          Type
        </legend>
        {EVENT_TYPES.map((type) => {
          const pressed = types.includes(type)
          const count = counts.get(type) ?? 0
          return (
            <button
              key={type}
              type="button"
              aria-pressed={pressed}
              aria-label={`${EVENT_TYPE_LABELS[type]}, ${formatCount(count)} ${count === 1 ? "event" : "events"}`}
              onClick={() => {
                onToggleType(type)
              }}
              style={eventTypeStyle(type)}
              className={cn(
                "inline-flex h-[1.625rem] cursor-pointer items-center gap-2 rounded-sm border border-rule-strong px-2 text-xs text-text-muted",
                "transition-colors duration-(--duration-fast) ease-out hover:border-border hover:text-text",
                pressed &&
                  "border-(--type-color) bg-(--type-tint) font-medium text-text hover:border-(--type-color)",
              )}
            >
              <EventTypeSwatch type={type} />
              {EVENT_TYPE_LABELS[type]}
              <span className="min-w-[2ch] text-right font-mono text-2xs text-text-muted">
                {formatCount(count)}
              </span>
            </button>
          )
        })}
      </fieldset>
      {filtered ? (
        <Button variant="ghost" size="sm" onClick={onClear}>
          Clear filters
        </Button>
      ) : null}
    </div>
  )
}

function ProblemBanner({
  online,
  error,
  onRetry,
}: {
  online: boolean
  error: unknown
  onRetry: () => void
}) {
  const unexpected =
    error instanceof ApiError &&
    (error.details.kind === "decode" ||
      (error.details.kind === "http" && error.details.status < 500))

  return (
    <div
      role="alert"
      className="flex items-center gap-3 border-b border-rule bg-danger-tint px-6 py-2"
    >
      {online ? (
        <TriangleAlertIcon
          aria-hidden="true"
          className="size-4 shrink-0 text-danger"
        />
      ) : (
        <WifiOffIcon
          aria-hidden="true"
          className="size-4 shrink-0 text-danger"
        />
      )}
      <p className="flex-1">
        <ProblemMessage online={online} unexpected={unexpected} />
      </p>
      {online ? (
        <Button variant="outline" size="sm" onClick={onRetry}>
          Try now
        </Button>
      ) : null}
    </div>
  )
}

function ProblemMessage({
  online,
  unexpected,
}: {
  online: boolean
  unexpected: boolean
}) {
  if (!online) {
    return (
      <>
        <strong className="font-medium">You&apos;re offline.</strong> New events
        will appear when your connection is back.
      </>
    )
  }
  if (unexpected) {
    return (
      <>
        <strong className="font-medium">
          Path couldn&apos;t load new events.
        </strong>{" "}
        Trying again automatically. Reload the page if this keeps happening.
      </>
    )
  }
  return (
    <>
      <strong className="font-medium">Can&apos;t reach Path.</strong> The list
      may be out of date; trying again automatically.
    </>
  )
}

function LoadingState({ failing }: { failing: boolean }) {
  return (
    <div aria-busy={!failing} className="flex min-h-0 flex-1 flex-col">
      <EventListHeader />
      <p className="px-6 py-4 text-text-muted">
        {failing
          ? "Events will appear once Path is reachable."
          : "Loading the latest events…"}
      </p>
    </div>
  )
}

function NoMatches({ onClear }: { onClear: () => void }) {
  return (
    <div className="px-6 py-8 text-text-muted">
      <p>
        <strong className="font-medium text-text">No events match.</strong> Try
        another name or type, or clear the filters.
      </p>
      <Button variant="outline" size="sm" className="mt-3" onClick={onClear}>
        Clear filters
      </Button>
    </div>
  )
}
