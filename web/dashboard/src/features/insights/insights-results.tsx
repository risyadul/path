import { SegmentedControl } from "@/components/segmented-control"
import {
  formatBucket,
  formatNumber,
  formatPercent,
  percentChange,
} from "@/features/analysis/format"
import { Chart } from "@/features/charts/chart"
import {
  describeInsightsChart,
  insightsChartOption,
} from "@/features/charts/insights-option"
import type { ChartTheme } from "@/features/charts/types"
import type { Granularity } from "@/lib/api/analysis"
import { ScrollRegion } from "@/components/scroll-region"
import { cn } from "@/lib/utils"
import type { CSSProperties } from "react"
import { useCallback, useState } from "react"
import type { ChartType } from "./insights-search"
import type { InsightsRow } from "./rows"

const swatchStyle = (row: InsightsRow): CSSProperties => ({
  background: `var(--chart-${String((row.colorIndex % 8) + 1)})`,
})

function trend(change: number): { arrow: string; word: string } {
  if (change > 0) return { arrow: "▲", word: "up" }
  if (change < 0) return { arrow: "▼", word: "down" }
  return { arrow: "■", word: "no change" }
}

function Change({ row }: { row: InsightsRow }) {
  if (!row.previous) return null
  const change = percentChange(row.total, row.previous.total)
  if (change === null) {
    return <span className="text-text-subtle">no earlier data</span>
  }
  const { arrow, word } = trend(change)
  return (
    <span className="text-text-muted">
      <span aria-hidden="true" className="mr-0.5 text-[0.6rem]">
        {arrow}
      </span>
      <span className="sr-only">{word}</span>
      {formatPercent(Math.abs(change))}
    </span>
  )
}

function Legend({
  rows,
  hidden,
  onToggle,
}: {
  rows: readonly InsightsRow[]
  hidden: ReadonlySet<string>
  onToggle: (key: string) => void
}) {
  return (
    <ul
      aria-label="Series in the chart"
      className={cn(
        "grid min-w-0 flex-1 gap-px",
        // Breakdown values are short; series names need room.
        rows.some((row) => row.breakdown !== null)
          ? "sm:grid-cols-[repeat(auto-fill,minmax(10rem,1fr))]"
          : "sm:grid-cols-[repeat(auto-fill,minmax(17rem,1fr))]",
      )}
    >
      {rows.map((row) => {
        const shown = !hidden.has(row.key)
        return (
          <li key={row.key}>
            <button
              type="button"
              aria-pressed={shown}
              aria-label={`${row.letter} ${row.name}, total ${formatNumber(row.total)}. ${shown ? "Shown" : "Hidden"} in chart`}
              title={shown ? "Hide from chart" : "Show in chart"}
              onClick={() => {
                onToggle(row.key)
              }}
              className={cn(
                "grid w-full cursor-pointer grid-cols-[0.75rem_1rem_minmax(0,1fr)_auto] items-baseline gap-x-2 rounded-xs px-2 py-1 text-left transition-colors duration-(--duration-fast) ease-out hover:bg-surface-hover",
                !shown && "opacity-55",
              )}
            >
              <i
                aria-hidden="true"
                style={swatchStyle(row)}
                className={cn(
                  "inline-block h-0.5 w-3 self-center",
                  !shown && "bg-transparent! outline-1 outline-rule-strong",
                )}
              />
              <span className="font-mono text-2xs text-text-subtle">
                {row.letter}
              </span>
              <span className="truncate text-xs" title={row.name}>
                {/* With a breakdown the value tells rows apart; the letter names the series. */}
                {row.breakdown ?? row.name}
              </span>
              <span className="text-right font-mono text-sm font-medium">
                {formatNumber(row.total)}
                {row.previous ? (
                  <span className="block text-2xs font-normal">
                    <Change row={row} />
                  </span>
                ) : null}
              </span>
            </button>
          </li>
        )
      })}
    </ul>
  )
}

function DataTable({
  rows,
  granularity,
  compare,
}: {
  rows: readonly InsightsRow[]
  granularity: Granularity
  compare: boolean
}) {
  const buckets = rows[0]?.points.map(({ t }) => t) ?? []
  const numeric = "px-3 text-right font-mono tabular-nums whitespace-nowrap"
  return (
    <ScrollRegion
      label="Insights values table"
      className="border-t border-rule-strong"
    >
      <table className="w-max min-w-full border-collapse text-xs">
        <caption className="sr-only">
          Values for each series by {granularity}
        </caption>
        <thead>
          <tr className="caps h-8 border-b border-rule text-left">
            <th
              scope="col"
              className="sticky left-0 z-10 min-w-56 bg-surface pr-3 font-medium"
            >
              Series
            </th>
            <th scope="col" className={cn(numeric, "font-medium")}>
              Total
            </th>
            {compare ? (
              <>
                <th scope="col" className={cn(numeric, "font-medium")}>
                  Previous
                </th>
                <th scope="col" className={cn(numeric, "font-medium")}>
                  Change
                </th>
              </>
            ) : null}
            {buckets.map((bucket) => (
              <th
                key={bucket}
                scope="col"
                className={cn(numeric, "font-medium normal-case")}
              >
                {formatBucket(bucket, granularity)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr
              key={row.key}
              className="h-8 border-b border-rule hover:bg-surface-hover"
            >
              <th
                scope="row"
                className="sticky left-0 z-10 max-w-72 bg-surface pr-3 text-left font-normal"
              >
                <span className="flex items-center gap-2">
                  <i
                    aria-hidden="true"
                    style={swatchStyle(row)}
                    className="inline-block size-2 shrink-0"
                  />
                  <span className="font-mono text-2xs text-text-subtle">
                    {row.letter}
                  </span>
                  <span className="truncate" title={row.name}>
                    {row.name}
                  </span>
                </span>
              </th>
              <td className={cn(numeric, "font-medium")}>
                {formatNumber(row.total)}
              </td>
              {compare ? (
                <>
                  <td className={cn(numeric, "text-text-muted")}>
                    {row.previous ? formatNumber(row.previous.total) : "–"}
                  </td>
                  <td className={numeric}>
                    <Change row={row} />
                  </td>
                </>
              ) : null}
              {row.points.map((point) => (
                <td
                  key={point.t}
                  className={cn(numeric, point.v === 0 && "text-text-subtle")}
                >
                  {formatNumber(point.v)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </ScrollRegion>
  )
}

export function InsightsResults({
  rows,
  chart,
  onChartChange,
  granularity,
  rangeText,
  compare,
}: {
  rows: readonly InsightsRow[]
  chart: ChartType
  onChartChange: (chart: ChartType) => void
  granularity: Granularity
  rangeText: string
  compare: boolean
}) {
  const [hidden, setHidden] = useState<ReadonlySet<string>>(new Set())
  const build = useCallback(
    (theme: ChartTheme) =>
      insightsChartOption({ rows, hidden, chart, granularity, theme }),
    [rows, hidden, chart, granularity],
  )
  const allZero = rows.every((row) => row.total === 0)

  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <Legend
          rows={rows}
          hidden={hidden}
          onToggle={(key) => {
            setHidden((current) => {
              const next = new Set(current)
              if (!next.delete(key)) next.add(key)
              return next
            })
          }}
        />
        <SegmentedControl
          label="Chart type"
          value={chart}
          options={[
            { value: "line", label: "Line" },
            { value: "bar", label: "Bar" },
          ]}
          onChange={onChartChange}
        />
      </div>
      {allZero ? (
        <p className="text-text-muted">
          <strong className="font-medium text-text">
            Nothing matched in this range.
          </strong>{" "}
          Try a longer range or fewer filters.
        </p>
      ) : null}
      <Chart
        className="h-72"
        build={build}
        description={describeInsightsChart({
          rows,
          hidden,
          chart,
          rangeText,
          granularity,
        })}
      />
      <DataTable rows={rows} granularity={granularity} compare={compare} />
    </div>
  )
}
