import type { ParityDay } from "@/lib/api/parity"
import { formatDiff, formatDayShort } from "./format"

const WIDTH = 132
const HEIGHT = 28
const PAD = 3
/** The y axis always shows at least ±5% so the ±2% band reads the same in every row. */
const MIN_EXTENT = 0.05
/** Larger differences are drawn at the edge, so one outlier does not flatten the rest. */
const MAX_EXTENT = 0.2

export type SparkPoint = {
  day: string
  x: number
  y: number | null
  within: boolean
  clipped: boolean
}

/**
 * Lays out one point per window day. Days without a row, and days with no
 * Mixpanel count (no ratio), have no y; the line breaks there.
 */
export function sparkGeometry(
  days: readonly string[],
  daily: readonly ParityDay[],
  tolerance: number,
) {
  const byDay = new Map(daily.map((d) => [d.day, d]))
  const largest = Math.max(
    0,
    ...daily.map((d) => (d.diff_ratio === null ? 0 : Math.abs(d.diff_ratio))),
  )
  const extent = Math.min(
    MAX_EXTENT,
    Math.max(MIN_EXTENT, tolerance * 2, largest),
  )
  const step = days.length > 1 ? (WIDTH - PAD * 2) / (days.length - 1) : 0
  const yOf = (ratio: number) =>
    HEIGHT / 2 - (ratio / extent) * (HEIGHT / 2 - PAD)
  const points: SparkPoint[] = days.map((day, index) => {
    const row = byDay.get(day)
    const ratio = row?.diff_ratio ?? null
    const clamped =
      ratio === null ? null : Math.max(-extent, Math.min(extent, ratio))
    return {
      day,
      x: days.length > 1 ? PAD + index * step : WIDTH / 2,
      y: clamped === null ? null : yOf(clamped),
      within: row?.within ?? false,
      clipped: ratio !== null && Math.abs(ratio) > extent,
    }
  })
  const segments: string[] = []
  let current = ""
  for (const point of points) {
    if (point.y === null) {
      if (current) segments.push(current)
      current = ""
      continue
    }
    current += `${current ? "L" : "M"}${point.x.toFixed(1)} ${point.y.toFixed(1)}`
  }
  if (current) segments.push(current)
  return {
    points,
    path: segments.join(""),
    bandTop: yOf(tolerance),
    bandBottom: yOf(-tolerance),
    zero: yOf(0),
  }
}

/** Plain-language summary of a sparkline for screen readers and tooltips. */
export function sparkSummary(
  days: readonly string[],
  daily: readonly ParityDay[],
  tolerance: number,
): string {
  const withRatio = daily.filter((d) => d.diff_ratio !== null)
  const within = daily.filter((d) => d.within).length
  const missing = days.length - daily.length
  const parts = [
    `${String(within)} of ${String(days.length)} days within ±${formatDiff(tolerance, false)}`,
  ]
  const worst = withRatio.reduce<ParityDay | undefined>(
    (best, d) =>
      best === undefined ||
      Math.abs(d.diff_ratio ?? 0) > Math.abs(best.diff_ratio ?? 0)
        ? d
        : best,
    undefined,
  )
  if (worst?.diff_ratio != null) {
    parts.push(
      `largest difference ${formatDiff(worst.diff_ratio)} on ${formatDayShort(worst.day)}`,
    )
  }
  const pathOnlyDays = daily.filter(
    (d) => d.source_count === 0 && d.path_count > 0,
  ).length
  if (pathOnlyDays > 0) {
    parts.push(
      `${String(pathOnlyDays)} days with Path events but none in Mixpanel`,
    )
  }
  if (missing > 0) parts.push(`${String(missing)} days not computed`)
  return `Daily difference: ${parts.join(", ")}.`
}

export function DiffSparkline({
  days,
  daily,
  tolerance,
}: {
  days: readonly string[]
  daily: readonly ParityDay[]
  tolerance: number
}) {
  const { points, path, bandTop, bandBottom, zero } = sparkGeometry(
    days,
    daily,
    tolerance,
  )
  const summary = sparkSummary(days, daily, tolerance)
  return (
    <svg
      role="img"
      aria-label={summary}
      viewBox={`0 0 ${String(WIDTH)} ${String(HEIGHT)}`}
      width={WIDTH}
      height={HEIGHT}
      className="block overflow-visible"
    >
      <title>{summary}</title>
      <rect
        x={0}
        y={bandTop}
        width={WIDTH}
        height={bandBottom - bandTop}
        className="fill-live-tint"
      />
      <line
        x1={0}
        x2={WIDTH}
        y1={zero}
        y2={zero}
        className="stroke-rule-strong"
        strokeWidth={1}
        strokeDasharray="2 2"
      />
      <path
        d={path}
        fill="none"
        className="stroke-text-muted"
        strokeWidth={1.25}
        strokeLinejoin="round"
      />
      {points.map((point) =>
        point.y === null ? (
          <line
            key={point.day}
            x1={point.x}
            x2={point.x}
            y1={HEIGHT - 2}
            y2={HEIGHT}
            className="stroke-border"
            strokeWidth={1}
          />
        ) : (
          <circle
            key={point.day}
            cx={point.x}
            cy={point.y}
            r={point.within ? 1.6 : 2.4}
            className={point.within ? "fill-text-muted" : "fill-danger"}
          />
        ),
      )}
    </svg>
  )
}
