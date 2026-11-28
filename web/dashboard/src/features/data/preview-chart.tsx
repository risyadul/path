import { formatNumber } from "@/features/analysis/format"
import { cn } from "@/lib/utils"

const WIDTH = 300
const HEIGHT = 56
const GAP = 2

const dayLabel = new Intl.DateTimeFormat("en-GB", {
  day: "numeric",
  month: "short",
  timeZone: "UTC",
})

const formatDay = (date: string) =>
  dayLabel.format(new Date(`${date}T00:00:00Z`))

/**
 * Daily matches as hairline-based bars, drawn in ink like the rest of the
 * instrument. Small enough to redraw on every keystroke; the text summary
 * carries the same numbers for screen readers.
 */
export function PreviewChart({
  days,
  className,
}: {
  days: readonly { date: string; count: number }[]
  className?: string
}) {
  const max = Math.max(1, ...days.map((day) => day.count))
  const slot = WIDTH / Math.max(1, days.length)
  const busiest = days.reduce<{ date: string; count: number } | null>(
    (best, day) => (day.count > (best?.count ?? 0) ? day : best),
    null,
  )
  const total = days.reduce((sum, day) => sum + day.count, 0)
  const first = days[0]
  const last = days.at(-1)
  const summary =
    busiest === null
      ? `No matches on any of the last ${String(days.length)} days.`
      : `${formatNumber(total)} matches over ${String(days.length)} days; the busiest day was ${formatDay(busiest.date)} with ${formatNumber(busiest.count)}.`

  return (
    <figure className={cn("grid gap-1", className)}>
      <svg
        role="img"
        aria-label={summary}
        viewBox={`0 0 ${String(WIDTH)} ${String(HEIGHT)}`}
        preserveAspectRatio="none"
        className="h-14 w-full overflow-visible"
      >
        {days.map((day, index) => {
          const height =
            day.count === 0 ? 0 : Math.max(2, (day.count / max) * (HEIGHT - 4))
          return (
            <rect
              key={day.date}
              x={index * slot + GAP / 2}
              y={HEIGHT - height}
              width={Math.max(1, slot - GAP)}
              height={height}
              className="fill-text"
            >
              <title>{`${formatDay(day.date)}: ${formatNumber(day.count)}`}</title>
            </rect>
          )
        })}
        <line
          x1={0}
          x2={WIDTH}
          y1={HEIGHT - 0.5}
          y2={HEIGHT - 0.5}
          className="stroke-rule-strong"
          strokeWidth={1}
          vectorEffect="non-scaling-stroke"
        />
      </svg>
      {first && last ? (
        <figcaption className="flex justify-between font-mono text-2xs text-text-subtle">
          <span>{formatDay(first.date)}</span>
          <span>{formatDay(last.date)}</span>
        </figcaption>
      ) : null}
    </figure>
  )
}
