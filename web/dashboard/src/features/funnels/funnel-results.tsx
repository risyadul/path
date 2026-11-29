import {
  formatNumber,
  formatPercent,
  formatSeconds,
} from "@/features/analysis/format"
import { breakdownLabel } from "@/features/insights/rows"
import type { FunnelResult, FunnelStep } from "@/lib/api/analysis"
import { ScrollRegion } from "@/components/scroll-region"
import { cn } from "@/lib/utils"

const numeric = "px-3 text-right font-mono tabular-nums whitespace-nowrap"
const stepNumber = (index: number) => String(index + 1).padStart(2, "0")

/** People lost between the previous step and this one. */
export function droppedOff(steps: readonly FunnelStep[], index: number) {
  const step = steps[index]
  const previous = steps[index - 1]
  if (!step || !previous) return null
  const count = Math.max(0, previous.count - step.count)
  return { count, ratio: previous.count === 0 ? 0 : count / previous.count }
}

function StepBar({
  steps,
  index,
}: {
  steps: readonly FunnelStep[]
  index: number
}) {
  const step = steps[index]
  if (!step) return null
  const reached = Math.min(1, Math.max(0, step.conversion_from_first))
  const before =
    index === 0
      ? 1
      : Math.min(1, Math.max(0, steps[index - 1]?.conversion_from_first ?? 1))
  return (
    <div aria-hidden="true" className="relative h-5 w-full bg-surface-sunken">
      <div
        className="absolute inset-y-0 left-0 bg-[repeating-linear-gradient(135deg,var(--rule-strong)_0_2px,transparent_2px_6px)]"
        style={{ width: `${String(before * 100)}%` }}
      />
      <div
        className="absolute inset-y-0 left-0 bg-chart-1 transition-[width] duration-(--duration-slow) ease-out"
        style={{ width: `${String(reached * 100)}%` }}
      />
    </div>
  )
}

export function FunnelSteps({ result }: { result: FunnelResult }) {
  const { steps } = result
  const first = steps[0]
  const last = steps.at(-1)
  if (!first || !last) return null

  return (
    <div className="grid gap-5">
      <div className="flex flex-wrap items-end gap-x-8 gap-y-2">
        <p>
          <span className="block font-mono text-xl font-medium tracking-tight">
            {formatPercent(last.conversion_from_first)}
          </span>
          <span className="text-text-muted">
            converted from first to last step
          </span>
        </p>
        <p className="text-text-muted">
          <span className="font-mono text-text">
            {formatNumber(last.count)}
          </span>{" "}
          of{" "}
          <span className="font-mono text-text">
            {formatNumber(first.count)}
          </span>{" "}
          people completed all {steps.length} steps
        </p>
      </div>
      <div
        className="flex flex-wrap items-center gap-4 text-xs text-text-muted"
        aria-hidden="true"
      >
        <span className="inline-flex items-center gap-1.5">
          <i className="inline-block size-2.5 bg-chart-1" /> Reached this step
        </span>
        <span className="inline-flex items-center gap-1.5">
          <i className="inline-block size-2.5 bg-[repeating-linear-gradient(135deg,var(--rule-strong)_0_2px,transparent_2px_4px)] outline-1 outline-rule-strong" />{" "}
          Dropped off before it
        </span>
      </div>
      <ScrollRegion label="Funnel steps table">
        <table className="w-full min-w-[46rem] border-collapse text-xs">
          <caption className="sr-only">
            People at each funnel step, with conversion and drop-off
          </caption>
          <thead>
            <tr className="caps h-8 border-b border-rule-strong text-left">
              <th scope="col" className="w-[34%] pr-3 font-medium">
                Step
              </th>
              <th scope="col" className={cn(numeric, "font-medium")}>
                People
              </th>
              <th scope="col" className={cn(numeric, "font-medium")}>
                Of first step
              </th>
              <th scope="col" className={cn(numeric, "font-medium")}>
                From previous
              </th>
              <th scope="col" className={cn(numeric, "font-medium")}>
                Dropped off
              </th>
              <th scope="col" className={cn(numeric, "font-medium")}>
                Median time
              </th>
            </tr>
          </thead>
          <tbody>
            {steps.map((step, index) => {
              const dropped = droppedOff(steps, index)
              return (
                <tr
                  key={`${String(index)}:${step.event}`}
                  className="border-b border-rule align-top hover:bg-surface-hover"
                >
                  <th scope="row" className="py-2 pr-3 text-left font-normal">
                    <span className="mb-1.5 flex items-baseline gap-2">
                      <span className="font-mono text-2xs text-text-subtle">
                        {stepNumber(index)}
                      </span>
                      <span className="truncate font-mono font-medium">
                        {step.event}
                      </span>
                    </span>
                    <StepBar steps={steps} index={index} />
                  </th>
                  <td className={cn(numeric, "py-2 text-sm font-medium")}>
                    {formatNumber(step.count)}
                  </td>
                  <td className={cn(numeric, "py-2 text-sm")}>
                    {formatPercent(step.conversion_from_first)}
                  </td>
                  <td className={cn(numeric, "py-2")}>
                    {index === 0
                      ? "–"
                      : formatPercent(step.conversion_from_previous)}
                  </td>
                  <td className={cn(numeric, "py-2")}>
                    {dropped ? (
                      <>
                        {formatNumber(dropped.count)}
                        <span className="block text-2xs text-text-muted">
                          {formatPercent(dropped.ratio)}
                        </span>
                      </>
                    ) : (
                      "–"
                    )}
                  </td>
                  <td className={cn(numeric, "py-2")}>
                    {index === 0
                      ? "–"
                      : formatSeconds(step.median_seconds_from_previous)}
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </ScrollRegion>
    </div>
  )
}

export function FunnelBreakdown({
  result,
  propertyName,
}: {
  result: FunnelResult
  propertyName: string
}) {
  const breakdowns = result.breakdowns ?? []
  if (breakdowns.length === 0) return null
  return (
    <section aria-labelledby="funnel-breakdown-title" className="grid gap-2">
      <h2 id="funnel-breakdown-title" className="caps text-text">
        By {propertyName}
      </h2>
      <ScrollRegion label={`Funnel by ${propertyName}`}>
        <table className="w-max min-w-full border-collapse text-xs">
          <caption className="sr-only">
            Funnel conversion for each value of {propertyName}
          </caption>
          <thead>
            <tr className="caps h-8 border-b border-rule-strong text-left">
              <th scope="col" className="pr-3 font-medium normal-case">
                <span className="caps">{propertyName}</span>
              </th>
              {result.steps.map((step, index) => (
                <th
                  key={`${String(index)}:${step.event}`}
                  scope="col"
                  className={cn(
                    numeric,
                    "max-w-40 truncate font-medium normal-case",
                  )}
                  title={step.event}
                >
                  <span className="caps">{stepNumber(index)}</span>{" "}
                  <span className="font-mono text-2xs text-text-muted">
                    {step.event}
                  </span>
                </th>
              ))}
              <th scope="col" className={cn(numeric, "font-medium")}>
                Converted
              </th>
            </tr>
          </thead>
          <tbody>
            {breakdowns.map((row) => {
              const last = row.steps.at(-1)
              const label = breakdownLabel({
                breakdown_value: row.value,
                is_other: row.is_other,
              })
              return (
                <tr
                  key={JSON.stringify([row.value, row.is_other === true])}
                  className="h-9 border-b border-rule hover:bg-surface-hover"
                >
                  <th
                    scope="row"
                    className="max-w-60 truncate pr-3 text-left font-mono font-normal"
                  >
                    {label}
                  </th>
                  {row.steps.map((step, index) => (
                    <td
                      key={`${String(index)}:${step.event}`}
                      className={numeric}
                    >
                      {formatNumber(step.count)}
                      {index > 0 ? (
                        <span className="ml-1.5 text-2xs text-text-muted">
                          {formatPercent(step.conversion_from_first)}
                        </span>
                      ) : null}
                    </td>
                  ))}
                  <td className={cn(numeric, "font-medium")}>
                    {last ? formatPercent(last.conversion_from_first) : "–"}
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </ScrollRegion>
    </section>
  )
}
