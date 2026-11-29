import {
  SegmentedControl,
  type SegmentOption,
} from "@/components/segmented-control"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { ResultsError } from "@/features/analysis/analysis-page"
import {
  formatDateTime,
  formatNumber,
  loadMoreLabel,
} from "@/features/analysis/format"
import { shortId } from "@/features/live/format"
import { formatRange, todayUtc } from "@/features/query/date-range"
import { useDebouncedValue } from "@/hooks/use-debounced-value"
import { fetchReplays, type ReplaySummary } from "@/lib/api/replays"
import { fetchSettings, settingsQueryKey } from "@/lib/api/settings"
import { cn } from "@/lib/utils"
import { useInfiniteQuery, useQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import {
  ChevronRightIcon,
  EyeOffIcon,
  PlayIcon,
  SearchIcon,
  XIcon,
} from "lucide-react"
import { useEffect, useState } from "react"
import {
  DEFAULT_REPLAY_RANGE,
  replaysRange,
  type ReplayRange,
  type ReplaysSearch,
} from "./replays-search"
import { formatPlayhead } from "./timeline"

const RANGE_OPTIONS = [
  { value: "today", label: "Today" },
  { value: "7d", label: "7D", title: "Last 7 days" },
  { value: "30d", label: "30D", title: "Last 30 days" },
  { value: "3m", label: "3M", title: "Last 3 months" },
] as const satisfies readonly SegmentOption<ReplayRange>[]

const ROW_GRID =
  "grid items-center gap-x-4 px-6 grid-cols-[2rem_minmax(0,1fr)_4.5rem_1rem] md:grid-cols-[2rem_minmax(0,1.1fr)_minmax(0,1.4fr)_minmax(8rem,0.7fr)_4.5rem_1rem]"

export function ReplaysScreen({
  projectId,
  search,
  onSearchChange,
}: {
  projectId: string
  search: ReplaysSearch
  onSearchChange: (search: ReplaysSearch) => void
}) {
  const range = replaysRange(search, todayUtc())
  const [draft, setDraft] = useState(search.screen ?? "")
  const screen = useDebouncedValue(draft.trim(), 300)
  useEffect(() => {
    if (screen !== (search.screen ?? "")) {
      onSearchChange({ ...search, screen: screen || undefined })
    }
    // Only typing writes the screen filter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [screen])

  const settings = useQuery({
    queryKey: settingsQueryKey(projectId),
    queryFn: ({ signal }) => fetchSettings(projectId, { signal }),
  })
  const filter = {
    from: range.from,
    to: range.to,
    personId: search.person,
    screen: search.screen,
  }
  const replays = useInfiniteQuery({
    queryKey: ["replays", projectId, filter],
    queryFn: ({ pageParam, signal }) =>
      fetchReplays(projectId, filter, { cursor: pageParam, signal }),
    initialPageParam: null as string | null,
    getNextPageParam: (page) => page.next_cursor,
  })
  const rows = replays.data?.pages.flatMap((page) => page.replays) ?? []
  const replayOff = settings.data && !settings.data.replay.enabled

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="flex flex-wrap items-end justify-between gap-4 px-6 pt-6 pb-4">
        <div>
          <h1>Replays</h1>
          <p className="mt-1 text-text-muted">
            Recorded sessions, newest first. Screens are masked on the device
            before upload.
          </p>
        </div>
      </header>
      <div
        role="search"
        aria-label="Filter replays"
        className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-rule-strong px-6 pb-3"
      >
        <SegmentedControl
          label="Date range"
          value={search.range ?? DEFAULT_REPLAY_RANGE}
          options={RANGE_OPTIONS}
          onChange={(value) => {
            onSearchChange({
              ...search,
              range: value === DEFAULT_REPLAY_RANGE ? undefined : value,
            })
          }}
        />
        <span className="font-mono text-xs text-text-muted">
          {formatRange(range)}
        </span>
        <div className="relative w-full sm:w-64">
          <SearchIcon
            aria-hidden="true"
            className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-text-muted"
          />
          <label htmlFor="replays-screen" className="sr-only">
            Sessions that showed a screen
          </label>
          <Input
            id="replays-screen"
            type="search"
            autoComplete="off"
            spellCheck={false}
            placeholder="Showed screen…"
            className="pl-8 font-mono text-xs md:text-xs"
            value={draft}
            maxLength={255}
            onChange={(event) => {
              setDraft(event.target.value)
            }}
          />
        </div>
        {search.person ? (
          <span className="inline-flex h-7 items-center gap-1 rounded-sm border border-rule-strong bg-surface-sunken pr-1 pl-2 text-xs">
            Person <span className="font-mono">{shortId(search.person)}</span>
            <Button
              variant="ghost"
              size="icon-xs"
              aria-label="Show every person's sessions"
              onClick={() => {
                onSearchChange({ ...search, person: undefined })
              }}
            >
              <XIcon aria-hidden="true" />
            </Button>
          </span>
        ) : null}
      </div>
      {replayOff ? <ReplayOffNotice /> : null}
      {replays.isError && rows.length === 0 ? (
        <div className="px-6 py-5">
          <ResultsError
            error={replays.error}
            onRetry={() => {
              void replays.refetch()
            }}
          />
        </div>
      ) : replays.isPending ? (
        <p className="px-6 py-4 text-text-muted">Loading replays…</p>
      ) : rows.length === 0 ? (
        <div className="px-6 py-8 text-text-muted">
          <p>
            <strong className="font-medium text-text">
              No recorded sessions in this range.
            </strong>{" "}
            {search.screen || search.person
              ? "Clear the filters or pick a longer range."
              : "Sessions appear here a few seconds after the SDK uploads them."}
          </p>
        </div>
      ) : (
        <section
          aria-label="Recorded sessions"
          className="min-h-0 flex-1 overflow-auto"
        >
          <div
            aria-hidden="true"
            className={cn(
              ROW_GRID,
              "sticky top-0 z-10 h-8 border-b border-rule bg-surface text-2xs font-medium tracking-wide text-text-subtle uppercase",
            )}
          >
            <span />
            <span>Person · started</span>
            <span className="max-md:hidden">Screens</span>
            <span className="max-md:hidden">Device</span>
            <span className="text-right">Length</span>
            <span />
          </div>
          <ol aria-label="Sessions, newest first">
            {rows.map((replay) => (
              <li key={replay.session_id}>
                <ReplayRow replay={replay} />
              </li>
            ))}
          </ol>
          {replays.hasNextPage ? (
            <div className="px-6 py-3">
              <Button
                variant="outline"
                size="sm"
                disabled={replays.isFetchingNextPage}
                onClick={() => {
                  void replays.fetchNextPage()
                }}
              >
                {loadMoreLabel(
                  {
                    loading: replays.isFetchingNextPage,
                    failed: replays.isFetchNextPageError,
                  },
                  "Load more sessions",
                )}
              </Button>
            </div>
          ) : null}
        </section>
      )}
    </div>
  )
}

function ReplayRow({ replay }: { replay: ReplaySummary }) {
  const who = replay.user_id ?? `Anonymous ${shortId(replay.person_id)}`
  return (
    <Link
      to="/replays/$sessionId"
      params={{ sessionId: replay.session_id }}
      aria-label={`${who}, ${formatDateTime(replay.started_at)}, ${formatPlayhead(replay.duration_ms)} long`}
      className={cn(
        ROW_GRID,
        "group min-h-12 py-2 shadow-[inset_0_-1px_0_var(--rule)] transition-colors duration-(--duration-fast) ease-out hover:bg-surface-hover focus-visible:-outline-offset-2",
      )}
    >
      <span
        aria-hidden="true"
        className="grid size-7 place-items-center rounded-full border border-rule-strong text-text-muted transition-colors duration-(--duration-fast) group-hover:border-accent group-hover:bg-accent group-hover:text-accent-foreground"
      >
        <PlayIcon className="size-3 translate-x-px" />
      </span>
      <span className="min-w-0">
        <span
          className={cn(
            "block truncate font-mono text-sm",
            replay.user_id ? "font-medium" : "text-text-muted",
          )}
        >
          {who}
        </span>
        <span className="block text-xs text-text-muted">
          {formatDateTime(replay.started_at)}
        </span>
      </span>
      <span className="min-w-0 max-md:hidden">
        <span className="block truncate text-xs">
          {replay.screens.length === 0
            ? "—"
            : replay.screens.slice(0, 4).join(" → ")}
          {replay.screens.length > 4
            ? ` +${String(replay.screens.length - 4)}`
            : ""}
        </span>
        <span className="flex gap-3 font-mono text-2xs text-text-subtle">
          <span>{formatNumber(replay.touch_count)} touches</span>
          <span>{formatNumber(replay.event_count)} events</span>
          {replay.secure_frame_count > 0 ? (
            <span className="inline-flex items-center gap-1 text-warning">
              <EyeOffIcon aria-hidden="true" className="size-3" />
              hidden screens
            </span>
          ) : null}
        </span>
      </span>
      <span className="min-w-0 text-xs max-md:hidden">
        <span className="block truncate">{replay.device_model || "—"}</span>
        <span className="block truncate text-text-muted">
          {replay.os_name} {replay.os_version} · v{replay.app_version}
        </span>
      </span>
      <span className="text-right font-mono text-xs">
        {formatPlayhead(replay.duration_ms)}
      </span>
      <ChevronRightIcon
        aria-hidden="true"
        className="size-3.5 text-text-subtle transition-transform duration-(--duration-fast) group-hover:translate-x-0.5 group-hover:text-text"
      />
    </Link>
  )
}

function ReplayOffNotice() {
  return (
    <div
      role="status"
      className="mx-6 mt-4 flex flex-wrap items-center gap-x-3 gap-y-1 rounded-sm border border-rule bg-warning-tint px-4 py-3"
    >
      <p className="flex-1">
        <strong className="font-medium">Replay is off for this project.</strong>{" "}
        SDKs record nothing until an owner or admin turns it on.
      </p>
      <Button asChild variant="outline" size="sm">
        <Link to="/settings">Open settings</Link>
      </Button>
    </div>
  )
}
