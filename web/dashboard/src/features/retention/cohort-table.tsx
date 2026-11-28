import { formatNumber, formatPercent } from "@/features/analysis/format"
import { formatDay } from "@/features/query/date-range"
import type { Cohort } from "@/lib/api/analysis"
import { ScrollRegion } from "@/components/scroll-region"
import { cn } from "@/lib/utils"
import type { CSSProperties } from "react"
import type { RetentionPeriod } from "./retention-search"

/** Upper bounds (inclusive) of each shading step, as retention ratios. */
const HEAT_STEPS = [0.05, 0.15, 0.3, 0.5, 0.75, 1] as const

/** Shading step 1–6 for a ratio, or 0 for nobody returning. */
export function heatLevel(ratio: number): number {
  if (!(ratio > 0)) return 0
  const index = HEAT_STEPS.findIndex((bound) => ratio <= bound)
  return index === -1 ? HEAT_STEPS.length : index + 1
}

function heatStyle(level: number): CSSProperties | undefined {
  if (level === 0) return undefined
  return {
    background: `var(--heat-${String(level)})`,
    color: `var(--heat-${String(level)}-text)`,
  }
}

export type CohortRow = {
  key: string
  label: string
  size: number
  values: readonly number[]
}

/**
 * The size-weighted average over every cohort that has reached each period,
 * so later columns are not dragged down by cohorts too young to have them.
 */
export function averageRow(
  cohorts: readonly Cohort[],
  periods: number,
): CohortRow {
  const values: number[] = []
  const total = cohorts.reduce((sum, cohort) => sum + cohort.size, 0)
  for (let period = 0; period < periods; period += 1) {
    const reached = cohorts.filter((cohort) => period < cohort.values.length)
    if (reached.length === 0) break
    const size = reached.reduce((sum, cohort) => sum + cohort.size, 0)
    const returned = reached.reduce(
      (sum, cohort) => sum + (cohort.values[period] ?? 0),
      0,
    )
    // Scaled to everyone, so the cell reads as a share of all cohorts.
    values.push(size === 0 ? 0 : (returned / size) * total)
  }
  return { key: "all", label: "All cohorts", size: total, values }
}

const periodLabel = (period: RetentionPeriod, index: number) =>
  `${period === "day" ? "Day" : "Week"} ${String(index)}`

function Cell({
  value,
  size,
  shaded,
  label,
  estimated,
}: {
  value: number | undefined
  size: number
  shaded: boolean
  label: string
  estimated?: boolean
}) {
  if (value === undefined) {
    return (
      <td className="border-l border-surface">
        <span className="sr-only">{label}: not reached yet</span>
      </td>
    )
  }
  const ratio = size === 0 ? 0 : value / size
  const level = heatLevel(ratio)
  return (
    <td
      style={shaded ? heatStyle(level) : undefined}
      className={cn(
        "border-l border-surface px-2 py-1 text-right font-mono tabular-nums whitespace-nowrap",
        !shaded && "border-rule",
        level === 0 && "text-text-subtle",
      )}
    >
      <span className="block text-xs font-medium">{formatPercent(ratio)}</span>
      <span className="block text-2xs opacity-90">
        {estimated ? "≈" : ""}
        {formatNumber(Math.round(value))}
      </span>
    </td>
  )
}

export function CohortTable({
  cohorts,
  period,
  periods,
  shaded,
}: {
  cohorts: readonly Cohort[]
  period: RetentionPeriod
  periods: number
  shaded: boolean
}) {
  const columns = Math.max(
    1,
    Math.min(
      periods,
      cohorts.reduce((max, cohort) => Math.max(max, cohort.values.length), 0),
    ),
  )
  const average = averageRow(cohorts, columns)
  const rows: (CohortRow & { estimated?: boolean })[] = [
    { ...average, estimated: true },
    ...cohorts.map((cohort) => ({
      key: cohort.start,
      label:
        period === "week"
          ? `Wk of ${formatDay(cohort.start, true)}`
          : formatDay(cohort.start, true),
      size: cohort.size,
      values: cohort.values.slice(0, columns),
    })),
  ]

  return (
    <ScrollRegion label="Retention by cohort">
      <table className="w-max min-w-full border-collapse text-xs">
        <caption className="sr-only">
          Share of each cohort that came back in each {period}. Each cell shows
          the percentage and the number of people.
        </caption>
        <thead>
          <tr className="caps h-8 border-b border-rule-strong text-left">
            <th
              scope="col"
              className="sticky left-0 z-10 bg-surface pr-4 font-medium"
            >
              Cohort
            </th>
            <th scope="col" className="px-3 text-right font-medium">
              People
            </th>
            {Array.from({ length: columns }, (_, index) => (
              <th
                key={index}
                scope="col"
                className="min-w-[4.5rem] px-2 text-right font-medium"
              >
                {periodLabel(period, index)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, rowIndex) => (
            <tr
              key={row.key}
              className={cn(
                "border-b border-surface",
                rowIndex === 0 && "border-b-2 border-b-rule-strong font-medium",
              )}
            >
              <th
                scope="row"
                className="sticky left-0 z-10 bg-surface pr-4 text-left font-normal whitespace-nowrap"
              >
                {rowIndex === 0 ? (
                  <span className="font-medium">{row.label}</span>
                ) : (
                  <span className="font-mono">{row.label}</span>
                )}
              </th>
              <td className="px-3 text-right font-mono tabular-nums">
                {formatNumber(row.size)}
              </td>
              {Array.from({ length: columns }, (_, index) => (
                <Cell
                  key={index}
                  value={row.values[index]}
                  size={row.size}
                  shaded={shaded}
                  label={periodLabel(period, index)}
                  estimated={row.estimated}
                />
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </ScrollRegion>
  )
}

/** Key for the shading scale, drawn from the same tokens as the cells. */
export function HeatLegend() {
  return (
    <div
      className="flex items-center gap-2 text-2xs text-text-muted"
      aria-hidden="true"
    >
      <span className="font-mono">0%</span>
      <span className="flex">
        {HEAT_STEPS.map((_, index) => (
          <i
            key={index}
            className="inline-block h-2.5 w-5"
            style={{ background: `var(--heat-${String(index + 1)})` }}
          />
        ))}
      </span>
      <span className="font-mono">100%</span>
    </div>
  )
}
