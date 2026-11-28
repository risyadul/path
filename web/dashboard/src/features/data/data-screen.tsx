import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { ResultsError } from "@/features/analysis/analysis-page"
import { formatDateTime, formatNumber } from "@/features/analysis/format"
import { EventTypeTag } from "@/features/live/event-type"
import { DefinedSwatch } from "@/features/pickers/event-picker"
import { useDebouncedValue } from "@/hooks/use-debounced-value"
import { fetchEventNames, type EventName } from "@/lib/api/analysis"
import {
  definedEventsQueryKey,
  fetchDefinedEvents,
  type DefinedEvent,
  type DefinedRule,
} from "@/lib/api/defined-events"
import { EVENT_TYPES, type EventType } from "@/lib/api/schemas"
import { cn } from "@/lib/utils"
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"
import { PlusIcon, SearchIcon } from "lucide-react"
import { useMemo, useState, type ReactNode } from "react"
import { toast } from "sonner"
import { MAX_DATA_QUERY_LENGTH, type DataSearch } from "./data-search"
import { DefinitionDrawer, type DrawerTarget } from "./definition-drawer"
import { emptyRule, ruleSummary } from "./rule"

const SEARCH_DEBOUNCE_MS = 200
const NAMES_LIMIT = 500

const DEFINED_GRID =
  "grid items-center gap-x-4 px-6 grid-cols-[minmax(0,1fr)_5rem] md:grid-cols-[minmax(10rem,0.8fr)_minmax(0,1.4fr)_6rem_9rem]"
const RAW_GRID =
  "grid items-center gap-x-4 px-6 grid-cols-[minmax(0,1fr)_5rem] md:grid-cols-[minmax(0,1.4fr)_8rem_6rem_9rem_6rem]"

const isEventType = (type: unknown): type is EventType =>
  EVENT_TYPES.includes(type as EventType)

/** Event types a rule can sensibly be defined over from the raw list. */
const DEFINABLE: readonly EventType[] = ["autocapture", "screen"]

function SectionHeader({
  id,
  title,
  count,
  children,
}: {
  id: string
  title: string
  count: string
  children?: ReactNode
}) {
  return (
    <div className="flex items-end justify-between gap-4 border-b border-rule-strong px-6 pt-6 pb-2">
      <h2 id={id} className="flex items-baseline gap-2 text-md font-semibold">
        {title}
        <span className="font-mono text-2xs font-normal text-text-subtle">
          {count}
        </span>
      </h2>
      {children}
    </div>
  )
}

type Head = { label: string; className?: string }

/** Column labels; on phones only the name and volume columns show. */
const DESKTOP_ONLY = "max-md:hidden"
const DEFINED_HEADS: readonly Head[] = [
  { label: "Name" },
  { label: "Rule", className: DESKTOP_ONLY },
  { label: "30 days", className: "text-right" },
  { label: "Last seen", className: DESKTOP_ONLY },
]
const RAW_HEADS: readonly Head[] = [
  { label: "Name" },
  { label: "Type", className: DESKTOP_ONLY },
  { label: "30 days", className: "text-right" },
  { label: "Last seen", className: DESKTOP_ONLY },
  { label: "", className: DESKTOP_ONLY },
]

function ColumnHeads({
  grid,
  heads,
}: {
  grid: string
  heads: readonly Head[]
}) {
  return (
    <div aria-hidden="true" className={cn(grid, "h-7 border-b border-rule")}>
      {heads.map((head) => (
        <span key={head.label} className={cn("caps", head.className)}>
          {head.label}
        </span>
      ))}
    </div>
  )
}

function lastSeen(name: EventName | undefined) {
  return name?.last_seen ? formatDateTime(name.last_seen) : "Never"
}

function DefinedRow({
  event,
  stats,
  onOpen,
}: {
  event: DefinedEvent
  stats: EventName | undefined
  onOpen: () => void
}) {
  const volume = stats?.count_30d
  return (
    <li>
      <button
        type="button"
        onClick={onOpen}
        aria-label={`${event.name}, ${volume === undefined || volume === null ? "volume loading" : `${formatNumber(volume)} in 30 days`}. Edit`}
        className={cn(
          DEFINED_GRID,
          "h-11 w-full cursor-pointer text-left shadow-[inset_0_-1px_0_var(--rule)] transition-colors duration-(--duration-fast) ease-out hover:bg-surface-hover focus-visible:-outline-offset-2",
        )}
      >
        <span className="flex min-w-0 items-center gap-2">
          <DefinedSwatch />
          <span className="truncate font-medium">{event.name}</span>
        </span>
        <span
          className="truncate font-mono text-2xs text-text-muted max-md:hidden"
          title={ruleSummary(event.rule)}
        >
          {ruleSummary(event.rule)}
        </span>
        <span className="text-right font-mono text-xs tabular-nums">
          {volume === undefined || volume === null ? "–" : formatNumber(volume)}
        </span>
        <span className="text-xs text-text-muted max-md:hidden">
          {lastSeen(stats)}
        </span>
      </button>
    </li>
  )
}

function RawRow({
  name,
  onDefine,
}: {
  name: EventName
  onDefine: ((rule: DefinedRule, label: string) => void) | null
}) {
  const type = isEventType(name.type) ? name.type : null
  const definable = type !== null && DEFINABLE.includes(type) && onDefine
  return (
    <li
      className={cn(
        RAW_GRID,
        "h-10 shadow-[inset_0_-1px_0_var(--rule)] transition-colors duration-(--duration-fast) ease-out hover:bg-surface-hover",
      )}
    >
      <span className="min-w-0 truncate font-mono text-xs font-medium">
        {name.event}
      </span>
      <span className="max-md:hidden">
        {type ? (
          <EventTypeTag type={type} />
        ) : (
          <span className="text-xs text-text-muted">{name.type ?? "—"}</span>
        )}
      </span>
      <span className="text-right font-mono text-xs tabular-nums">
        {formatNumber(name.count_30d ?? 0)}
      </span>
      <span className="text-xs text-text-muted max-md:hidden">
        {lastSeen(name)}
      </span>
      <span className="text-right max-md:hidden">
        {definable ? (
          <Button
            variant="ghost"
            size="xs"
            aria-label={`Define an event from ${name.event}`}
            onClick={() => {
              onDefine(
                {
                  version: 1,
                  match: "all",
                  conditions: [{ field: "event", op: "eq", value: name.event }],
                },
                name.event,
              )
            }}
          >
            Define
          </Button>
        ) : null}
      </span>
    </li>
  )
}

export function DataScreen({
  projectId,
  search,
  canWrite,
  onSearchChange,
}: {
  projectId: string
  search: DataSearch
  canWrite: boolean
  onSearchChange: (search: DataSearch, options?: { replace?: boolean }) => void
}) {
  const queryClient = useQueryClient()
  const [draft, setDraft] = useState(search.q ?? "")
  const debounced = useDebouncedValue(draft.trim(), SEARCH_DEBOUNCE_MS)
  const needle = debounced.toLowerCase()

  const definitions = useQuery({
    queryKey: definedEventsQueryKey(projectId),
    queryFn: ({ signal }) => fetchDefinedEvents(projectId, { signal }),
  })
  const definedStats = useQuery({
    queryKey: ["event-names", projectId, "defined", NAMES_LIMIT],
    queryFn: ({ signal }) =>
      fetchEventNames(projectId, {
        search: "",
        kind: "defined",
        limit: NAMES_LIMIT,
        signal,
      }),
    staleTime: 60_000,
  })
  const raw = useQuery({
    queryKey: ["event-names", projectId, "event", debounced],
    queryFn: ({ signal }) =>
      fetchEventNames(projectId, {
        search: debounced,
        kind: "event",
        limit: NAMES_LIMIT,
        signal,
      }),
    staleTime: 60_000,
    placeholderData: keepPreviousData,
  })

  const statsById = useMemo(
    () =>
      new Map(
        (definedStats.data ?? []).flatMap((name) =>
          name.defined_event_id ? [[name.defined_event_id, name] as const] : [],
        ),
      ),
    [definedStats.data],
  )
  const shownDefinitions = (definitions.data ?? []).filter(
    (event) =>
      needle === "" ||
      event.name.toLowerCase().includes(needle) ||
      ruleSummary(event.rule).toLowerCase().includes(needle),
  )
  const rawNames = (raw.data ?? []).filter((name) => name.kind !== "defined")

  const editing =
    search.edit === undefined
      ? undefined
      : definitions.data?.find((event) => event.id === search.edit)
  let target: DrawerTarget | null = null
  if (editing) target = { mode: "edit", event: editing }
  else if (search.draft)
    target = { mode: "new", name: search.draft.name, rule: search.draft.rule }

  const openDraft = (rule: DefinedRule, name?: string) => {
    onSearchChange({ ...search, edit: undefined, draft: { name, rule } })
  }
  const close = () => {
    onSearchChange({ ...search, edit: undefined, draft: undefined })
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <header className="flex flex-wrap items-end justify-between gap-4 px-6 pt-6 pb-4">
        <div>
          <h1>Data</h1>
          <p className="mt-1 max-w-prose text-text-muted">
            Defined events turn captured taps and screens into named events you
            can chart, funnel and retain, without shipping a new app version.
          </p>
        </div>
        {canWrite ? (
          <Button
            onClick={() => {
              openDraft(emptyRule())
            }}
          >
            <PlusIcon aria-hidden="true" />
            New defined event
          </Button>
        ) : null}
      </header>
      <div
        role="search"
        className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-rule-strong px-6 pb-3"
      >
        <div className="relative w-full sm:w-80">
          <SearchIcon
            aria-hidden="true"
            className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-text-muted"
          />
          <label htmlFor="data-search" className="sr-only">
            Search defined events and event names
          </label>
          <Input
            id="data-search"
            type="search"
            autoComplete="off"
            spellCheck={false}
            placeholder="Search events"
            className="pl-8 text-sm"
            maxLength={MAX_DATA_QUERY_LENGTH}
            value={draft}
            onChange={(event) => {
              setDraft(event.target.value)
              onSearchChange(
                { ...search, q: event.target.value.trim() || undefined },
                { replace: true },
              )
            }}
          />
        </div>
        {!canWrite ? (
          <p className="text-xs text-text-muted">
            You can view and preview definitions; ask a project admin to edit
            them.
          </p>
        ) : null}
      </div>

      <section aria-labelledby="defined-heading">
        <SectionHeader
          id="defined-heading"
          title="Defined events"
          count={definitions.data ? String(shownDefinitions.length) : "…"}
        />
        {definitions.isError ? (
          <div className="px-6 py-4">
            <ResultsError
              error={definitions.error}
              onRetry={() => void definitions.refetch()}
            />
          </div>
        ) : definitions.isPending ? (
          <p className="px-6 py-4 text-text-muted">Loading definitions…</p>
        ) : shownDefinitions.length === 0 ? (
          <p className="px-6 py-5 text-text-muted">
            {needle ? (
              <>No defined event matches “{debounced}”.</>
            ) : (
              <>
                <strong className="font-medium text-text">
                  No defined events yet.
                </strong>{" "}
                Open a tap in Live and choose “Define from this tap”, or start
                from an empty rule.
              </>
            )}
          </p>
        ) : (
          <>
            <ColumnHeads grid={DEFINED_GRID} heads={DEFINED_HEADS} />
            <ul aria-label="Defined events">
              {shownDefinitions.map((event) => (
                <DefinedRow
                  key={event.id}
                  event={event}
                  stats={statsById.get(event.id)}
                  onOpen={() => {
                    onSearchChange({
                      ...search,
                      draft: undefined,
                      edit: event.id,
                    })
                  }}
                />
              ))}
            </ul>
          </>
        )}
      </section>

      <section aria-labelledby="raw-heading" className="pb-8">
        <SectionHeader
          id="raw-heading"
          title="Event names"
          count={raw.data ? String(rawNames.length) : "…"}
        >
          <span className="text-xs text-text-muted">
            Seen in the last 90 days
          </span>
        </SectionHeader>
        {raw.isError ? (
          <div className="px-6 py-4">
            <ResultsError
              error={raw.error}
              onRetry={() => void raw.refetch()}
            />
          </div>
        ) : raw.isPending ? (
          <p className="px-6 py-4 text-text-muted">Loading event names…</p>
        ) : rawNames.length === 0 ? (
          <p className="px-6 py-5 text-text-muted">
            {needle
              ? `No event name contains “${debounced}”.`
              : "No events yet. Names appear once an app sends events."}
          </p>
        ) : (
          <>
            <ColumnHeads grid={RAW_GRID} heads={RAW_HEADS} />
            <ul aria-label="Event names">
              {rawNames.map((name) => (
                <RawRow
                  key={name.event}
                  name={name}
                  onDefine={
                    canWrite
                      ? (rule, label) => {
                          openDraft(rule, label)
                        }
                      : null
                  }
                />
              ))}
            </ul>
          </>
        )}
      </section>

      <DefinitionDrawer
        projectId={projectId}
        target={target}
        canWrite={canWrite}
        onClose={close}
        onSaved={(saved) => {
          void queryClient.invalidateQueries({
            queryKey: definedEventsQueryKey(projectId),
          })
          void queryClient.invalidateQueries({
            queryKey: ["event-names", projectId],
          })
          toast.success(
            saved ? `Saved “${saved.name}”` : "Defined event deleted",
          )
          close()
        }}
      />
    </div>
  )
}
