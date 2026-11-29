import {
  SegmentedControl,
  type SegmentOption,
} from "@/components/segmented-control"
import { Button } from "@/components/ui/button"
import { ResultsError } from "@/features/analysis/analysis-page"
import { formatNumber, formatPercent } from "@/features/analysis/format"
import { formatRange, todayUtc } from "@/features/query/date-range"
import {
  fetchHeatmap,
  fetchHeatmapScreens,
  type Heatmap,
  type HeatmapElement,
  type HeatmapKind,
} from "@/lib/api/heatmaps"
import { chunkCacheKey, fetchReplayChunk } from "@/lib/api/replays"
import { decodeReplayChunk, type Frame } from "@/lib/replay/decode"
import { cn } from "@/lib/utils"
import { keepPreviousData, useQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { PlayIcon } from "lucide-react"
import { useEffect, useState } from "react"
import { HeatmapStage } from "./heatmap-stage"
import {
  DEFAULT_HEATMAP_RANGE,
  heatmapRange,
  type HeatmapRange,
  type HeatmapsSearch,
} from "./heatmaps-search"

const RANGE_OPTIONS = [
  { value: "7d", label: "7D", title: "Last 7 days" },
  { value: "30d", label: "30D", title: "Last 30 days" },
  { value: "3m", label: "3M", title: "Last 3 months" },
] as const satisfies readonly SegmentOption<HeatmapRange>[]

const KIND_OPTIONS = [
  { value: "all", label: "All taps" },
  { value: "rage", label: "Rage" },
  { value: "dead", label: "Dead" },
] as const satisfies readonly SegmentOption<HeatmapKind>[]

export function HeatmapsScreen({
  projectId,
  search,
  onSearchChange,
}: {
  projectId: string
  search: HeatmapsSearch
  onSearchChange: (
    search: HeatmapsSearch,
    options?: { replace?: boolean },
  ) => void
}) {
  const range = heatmapRange(search, todayUtc())
  const kind: HeatmapKind = search.kind ?? "all"
  const screens = useQuery({
    queryKey: ["heatmap-screens", projectId, range],
    queryFn: ({ signal }) => fetchHeatmapScreens(projectId, range, { signal }),
  })
  const screen = search.screen ?? screens.data?.[0]?.screen_name

  // Open the most tapped screen when none is chosen.
  useEffect(() => {
    if (!search.screen && screen) {
      onSearchChange({ ...search, screen }, { replace: true })
    }
  }, [search, screen, onSearchChange])

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="px-6 pt-6 pb-4">
        <h1>Heatmaps</h1>
        <p className="mt-1 text-text-muted">
          Where people tap on each screen, over the newest recorded frame of
          that screen.
        </p>
      </header>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-rule-strong px-6 pb-3">
        <SegmentedControl
          label="Date range"
          value={search.range ?? DEFAULT_HEATMAP_RANGE}
          options={RANGE_OPTIONS}
          onChange={(value) => {
            onSearchChange({
              ...search,
              range: value === DEFAULT_HEATMAP_RANGE ? undefined : value,
            })
          }}
        />
        <span className="font-mono text-xs text-text-muted">
          {formatRange(range)}
        </span>
        <SegmentedControl
          label="Taps to show"
          value={kind}
          options={KIND_OPTIONS}
          onChange={(value) => {
            onSearchChange({
              ...search,
              kind: value === "all" ? undefined : value,
            })
          }}
        />
      </div>
      {screens.isError ? (
        <div className="px-6 py-5">
          <ResultsError
            error={screens.error}
            onRetry={() => {
              void screens.refetch()
            }}
          />
        </div>
      ) : screens.isPending ? (
        <p className="px-6 py-4 text-text-muted">Loading screens…</p>
      ) : screens.data.length === 0 ? (
        <div className="px-6 py-8 text-text-muted">
          <p>
            <strong className="font-medium text-text">
              No taps in this range.
            </strong>{" "}
            Heatmaps come from autocaptured taps; turn on autocapture in the SDK
            or pick a longer range.
          </p>
        </div>
      ) : (
        <div className="grid min-h-0 flex-1 lg:grid-cols-[15rem_minmax(0,1fr)_22rem]">
          <nav
            aria-label="Screens"
            className="min-h-0 overflow-auto border-rule-strong max-lg:max-h-48 max-lg:border-b lg:border-r"
          >
            <ol>
              {screens.data.map((item) => (
                <li key={item.screen_name}>
                  <button
                    type="button"
                    aria-current={
                      item.screen_name === screen ? "page" : undefined
                    }
                    onClick={() => {
                      onSearchChange({ ...search, screen: item.screen_name })
                    }}
                    className={cn(
                      "grid w-full cursor-pointer grid-cols-[minmax(0,1fr)_auto] gap-2 px-4 py-2 text-left shadow-[inset_0_-1px_0_var(--rule)]",
                      "transition-colors duration-(--duration-fast) hover:bg-surface-hover focus-visible:-outline-offset-2",
                      "aria-[current=page]:bg-selection aria-[current=page]:font-medium",
                    )}
                  >
                    <span className="truncate font-mono text-xs">
                      {item.screen_name}
                    </span>
                    <span className="font-mono text-2xs text-text-muted tabular-nums">
                      {formatNumber(item.taps)}
                    </span>
                  </button>
                </li>
              ))}
            </ol>
          </nav>
          {screen ? (
            <ScreenHeatmap
              projectId={projectId}
              range={range}
              screen={screen}
              kind={kind}
            />
          ) : null}
        </div>
      )}
    </div>
  )
}

function useHeatmapFrame(heatmap: Heatmap | undefined) {
  const url = heatmap?.frame?.chunk_url
  const chunk = useQuery({
    queryKey: chunkCacheKey(url ?? ""),
    queryFn: async ({ signal }) =>
      decodeReplayChunk(await fetchReplayChunk(url ?? "", { signal })),
    enabled: Boolean(url),
    staleTime: Infinity,
  })
  const record =
    heatmap?.frame && chunk.data
      ? chunk.data.records[heatmap.frame.record_index]
      : undefined
  const frame: Frame | null =
    record?.kind === "frame" && !record.secure ? record : null
  const state: "loading" | "ready" | "missing" = !heatmap
    ? "loading"
    : !url || chunk.isError || (chunk.data && !frame)
      ? "missing"
      : frame
        ? "ready"
        : "loading"
  return { frame, state }
}

function ScreenHeatmap({
  projectId,
  range,
  screen,
  kind,
}: {
  projectId: string
  range: { from: string; to: string }
  screen: string
  kind: HeatmapKind
}) {
  const heatmap = useQuery({
    queryKey: ["heatmap", projectId, range, screen, kind],
    queryFn: ({ signal }) =>
      fetchHeatmap(projectId, { ...range, screen, kind }, { signal }),
    placeholderData: keepPreviousData,
  })
  const { frame, state } = useHeatmapFrame(heatmap.data)
  const [highlighted, setHighlighted] = useState<HeatmapElement | null>(null)

  if (heatmap.isError) {
    return (
      <div className="px-6 py-5 lg:col-span-2">
        <ResultsError
          error={heatmap.error}
          onRetry={() => {
            void heatmap.refetch()
          }}
        />
      </div>
    )
  }
  if (!heatmap.data) {
    return (
      <p className="px-6 py-4 text-text-muted lg:col-span-2">
        Loading heatmap…
      </p>
    )
  }
  const data = heatmap.data
  return (
    <>
      <section
        aria-label={`Heatmap of ${screen}`}
        className="flex min-h-0 flex-col bg-surface-sunken"
      >
        <dl className="flex flex-wrap gap-x-5 gap-y-1 px-4 pt-3 text-xs">
          <Stat label="Taps" value={formatNumber(data.taps)} />
          <Stat
            label="Rage"
            value={formatNumber(data.rage_taps)}
            tone="danger"
          />
          <Stat
            label="Dead"
            value={formatNumber(data.dead_taps)}
            tone="warning"
          />
          <Stat label="People" value={formatNumber(data.persons)} />
        </dl>
        <HeatmapStage
          heatmap={data}
          frame={frame}
          frameState={state}
          highlighted={highlighted}
        />
        <div className="flex flex-wrap items-center justify-between gap-2 px-4 pb-3 text-2xs text-text-muted">
          <span className="flex items-center gap-2">
            Fewer
            <span
              aria-hidden="true"
              className="h-1.5 w-20 rounded-full bg-linear-to-r from-chart-1 via-chart-2 to-danger"
            />
            More taps
          </span>
          {data.frame ? (
            <Link
              to="/replays/$sessionId"
              params={{ sessionId: data.frame.session_id }}
              className="underline decoration-rule-strong underline-offset-2 hover:text-text"
            >
              Background from a session on{" "}
              {new Date(data.frame.captured_at).toLocaleDateString()}
            </Link>
          ) : null}
        </div>
      </section>
      <ElementRanking
        heatmap={data}
        screen={screen}
        onHighlight={setHighlighted}
      />
    </>
  )
}

function Stat({
  label,
  value,
  tone,
}: {
  label: string
  value: string
  tone?: "danger" | "warning"
}) {
  return (
    <div className="flex items-baseline gap-1.5">
      <dt className="text-text-subtle">{label}</dt>
      <dd
        className={cn(
          "font-mono font-medium",
          tone === "danger" && "text-danger",
          tone === "warning" && "text-warning",
        )}
      >
        {value}
      </dd>
    </div>
  )
}

function elementName(element: HeatmapElement) {
  return (
    element.target_text ??
    element.path_id ??
    (element.target_class || element.selector.split(">").at(-1) || "Element")
  )
}

function ElementRanking({
  heatmap,
  screen,
  onHighlight,
}: {
  heatmap: Heatmap
  screen: string
  onHighlight: (element: HeatmapElement | null) => void
}) {
  const top = heatmap.elements[0]?.taps ?? 0
  const [pinned, setPinned] = useState<HeatmapElement | null>(null)
  return (
    <section
      aria-labelledby="heatmap-elements-title"
      className="flex min-h-0 flex-col border-rule-strong max-lg:border-t lg:border-l"
    >
      <div className="flex items-center justify-between gap-2 border-b border-rule px-4 py-2">
        <h2 id="heatmap-elements-title" className="text-sm font-semibold">
          Most tapped elements
        </h2>
        <Button asChild variant="ghost" size="xs">
          <Link to="/replays" search={{ screen }}>
            <PlayIcon aria-hidden="true" />
            Sessions
          </Link>
        </Button>
      </div>
      {heatmap.elements.length === 0 ? (
        <p className="px-4 py-3 text-xs text-text-muted">
          No taps on this screen in the range.
        </p>
      ) : (
        <ol
          aria-label="Elements, most tapped first"
          className="min-h-0 flex-1 overflow-auto"
          onMouseLeave={() => {
            onHighlight(pinned)
          }}
        >
          {heatmap.elements.map((element, index) => {
            const share = heatmap.taps > 0 ? element.taps / heatmap.taps : 0
            return (
              <li key={`${element.selector}\u0000${element.path_id ?? ""}`}>
                <button
                  type="button"
                  aria-pressed={pinned === element}
                  // Pointer, keyboard focus and a click all outline the element on the screen.
                  onMouseEnter={() => {
                    onHighlight(element)
                  }}
                  onFocus={() => {
                    onHighlight(element)
                  }}
                  onBlur={() => {
                    onHighlight(pinned)
                  }}
                  onClick={() => {
                    const next = pinned === element ? null : element
                    setPinned(next)
                    onHighlight(next)
                  }}
                  className="grid w-full cursor-pointer grid-cols-[1.5rem_minmax(0,1fr)_auto] gap-x-2 px-4 py-2 text-left shadow-[inset_0_-1px_0_var(--rule)] transition-colors duration-(--duration-fast) hover:bg-surface-hover focus-visible:-outline-offset-2 aria-pressed:bg-selection"
                >
                  <span className="font-mono text-2xs text-text-subtle">
                    {String(index + 1).padStart(2, "0")}
                  </span>
                  <span className="min-w-0">
                    <span className="block truncate text-sm">
                      {elementName(element)}
                    </span>
                    <code className="block truncate font-mono text-2xs text-text-subtle">
                      {element.selector || "—"}
                    </code>
                    <svg
                      aria-hidden="true"
                      className="mt-1 h-1 w-full"
                      preserveAspectRatio="none"
                      viewBox="0 0 100 1"
                    >
                      <rect width="100" height="1" className="fill-rule" />
                      <rect
                        width={top > 0 ? (element.taps / top) * 100 : 0}
                        height="1"
                        className="fill-chart-1"
                      />
                    </svg>
                  </span>
                  <span className="text-right">
                    <span className="block font-mono text-xs tabular-nums">
                      {formatNumber(element.taps)}
                    </span>
                    <span className="block font-mono text-2xs text-text-subtle tabular-nums">
                      {formatPercent(share)}
                    </span>
                    {element.rage_taps > 0 || element.dead_taps > 0 ? (
                      <span className="block font-mono text-2xs">
                        {element.rage_taps > 0 ? (
                          <span className="text-danger">
                            {formatNumber(element.rage_taps)} rage{" "}
                          </span>
                        ) : null}
                        {element.dead_taps > 0 ? (
                          <span className="text-warning">
                            {formatNumber(element.dead_taps)} dead
                          </span>
                        ) : null}
                      </span>
                    ) : null}
                  </span>
                </button>
              </li>
            )
          })}
        </ol>
      )}
    </section>
  )
}
