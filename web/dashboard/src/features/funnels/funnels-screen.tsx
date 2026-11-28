import { NativeSelect } from "@/components/native-select"
import { Input } from "@/components/ui/input"
import {
  AnalysisPage,
  BuilderSection,
  QueryResults,
  ResultsMessage,
  useRunShortcut,
} from "@/features/analysis/analysis-page"
import { propertyLabel } from "@/features/pickers/property-label"
import { BreakdownPicker } from "@/features/pickers/property-picker"
import { rawEventOf } from "@/features/pickers/event-ref"
import { todayUtc } from "@/features/query/date-range"
import { QueryBar } from "@/features/query/query-bar"
import { SavedReports } from "@/features/reports/saved-reports"
import { fetchFunnel } from "@/lib/api/analysis"
import { keepPreviousData, skipToken, useQuery } from "@tanstack/react-query"
import { useCallback, useId, useMemo, useState } from "react"
import { FunnelBreakdown, FunnelSteps } from "./funnel-results"
import {
  DEFAULT_WINDOW_SECONDS,
  MAX_WINDOW_SECONDS,
  MIN_STEPS,
  MIN_WINDOW_SECONDS,
  validateFunnelsSearch,
  type FunnelsSearch,
} from "./funnels-search"
import { buildFunnelRequest } from "./request"
import { StepsEditor } from "./steps-editor"

const UNITS = [
  { value: 86_400, label: "days" },
  { value: 3_600, label: "hours" },
  { value: 60, label: "minutes" },
] as const

/** The largest unit that divides the window exactly, for editing. */
export function splitWindow(seconds: number): { amount: number; unit: number } {
  const unit = UNITS.find(({ value }) => seconds % value === 0)?.value ?? 60
  return { amount: Math.round(seconds / unit), unit }
}

function WindowEditor({
  seconds,
  onChange,
}: {
  seconds: number
  onChange: (seconds: number) => void
}) {
  const id = useId()
  const initial = splitWindow(seconds)
  const [amount, setAmount] = useState(String(initial.amount))
  const [unit, setUnit] = useState(initial.unit)
  const total = Number(amount) * unit
  // Follow outside changes (a saved report opened) without fighting typing.
  const [synced, setSynced] = useState(seconds)
  if (seconds !== synced) {
    setSynced(seconds)
    if (seconds !== total) {
      const next = splitWindow(seconds)
      setAmount(String(next.amount))
      setUnit(next.unit)
    }
  }
  const valid =
    Number.isInteger(Number(amount)) &&
    total >= MIN_WINDOW_SECONDS &&
    total <= MAX_WINDOW_SECONDS

  const commit = (nextAmount: string, nextUnit: number) => {
    const value = Number(nextAmount) * nextUnit
    if (
      Number.isInteger(Number(nextAmount)) &&
      value >= MIN_WINDOW_SECONDS &&
      value <= MAX_WINDOW_SECONDS
    ) {
      onChange(value)
    }
  }

  return (
    <div className="grid gap-1.5">
      <div className="flex gap-2">
        <Input
          id={`${id}-amount`}
          aria-label="Conversion window length"
          aria-invalid={!valid || undefined}
          aria-describedby={`${id}-hint`}
          inputMode="numeric"
          className="w-20 text-right font-mono text-xs md:text-xs"
          value={amount}
          onChange={(event) => {
            setAmount(event.target.value)
            commit(event.target.value, unit)
          }}
        />
        <NativeSelect
          aria-label="Conversion window unit"
          className="flex-1"
          value={unit}
          onChange={(event) => {
            const next = Number(event.target.value)
            setUnit(next)
            commit(amount, next)
          }}
        >
          {UNITS.map(({ value, label }) => (
            <option key={value} value={value}>
              {label}
            </option>
          ))}
        </NativeSelect>
      </div>
      <p
        id={`${id}-hint`}
        className={valid ? "text-xs text-text-muted" : "text-xs text-danger"}
      >
        {valid
          ? "Time allowed from the first step to the last."
          : "Use a whole number between 1 minute and 90 days."}
      </p>
    </div>
  )
}

export function FunnelsScreen({
  projectId,
  search,
  onSearchChange,
}: {
  projectId: string
  search: FunnelsSearch
  onSearchChange: (search: FunnelsSearch) => void
}) {
  const [today] = useState(() => todayUtc())
  const request = useMemo(
    () => buildFunnelRequest(search, today),
    [search, today],
  )
  const result = useQuery({
    queryKey: ["funnels", projectId, request],
    queryFn: request
      ? ({ signal }) => fetchFunnel(projectId, request, signal)
      : skipToken,
    placeholderData: keepPreviousData,
  })
  const { refetch } = result
  useRunShortcut(useCallback(() => void refetch(), [refetch]))

  const steps = search.steps ?? []
  const change = (patch: Partial<FunnelsSearch>) => {
    onSearchChange({ ...search, ...patch })
  }

  return (
    <AnalysisPage
      title="Funnels"
      description="Where people drop off on the way to a goal."
      busy={result.isFetching}
      actions={
        <SavedReports
          projectId={projectId}
          kind="funnels"
          search={search}
          normalize={validateFunnelsSearch}
          canSave={steps.length >= MIN_STEPS}
          emptyReason="Add at least two steps before saving"
          onOpen={onSearchChange}
        />
      }
      queryBar={
        <QueryBar
          projectId={projectId}
          query={search}
          today={today}
          rangeLabel="People who started in"
          onChange={change}
        />
      }
      builder={
        <>
          <BuilderSection
            index={1}
            title="Steps"
            aside={
              <span className="font-mono text-2xs text-text-subtle">
                {steps.length}/10
              </span>
            }
          >
            <StepsEditor
              projectId={projectId}
              steps={steps}
              onChange={(next) => {
                change({ steps: next.length > 0 ? next : undefined })
              }}
            />
          </BuilderSection>
          <BuilderSection index={2} title="Conversion window">
            <WindowEditor
              seconds={search.window ?? DEFAULT_WINDOW_SECONDS}
              onChange={(window) => {
                change({ window })
              }}
            />
          </BuilderSection>
          <BuilderSection index={3} title="Breakdown">
            <BreakdownPicker
              projectId={projectId}
              event={rawEventOf(steps[0])}
              value={search.breakdown}
              onChange={(breakdown) => {
                change({ breakdown })
              }}
            />
          </BuilderSection>
        </>
      }
    >
      {request === null ? (
        <ResultsMessage title="Add two steps to see the funnel">
          <p>
            Pick the event that starts the journey, then the events that should
            follow, for example <em>Cart Viewed</em> then <em>Order Created</em>
            . Each step shows how many people reached it and how long it took
            them.
          </p>
        </ResultsMessage>
      ) : (
        <QueryResults query={result}>
          {(data) =>
            data.steps[0]?.count === 0 ? (
              <ResultsMessage title="Nobody started this funnel in the selected range">
                <p>
                  Try a longer range, or check the first step and its filters.
                </p>
              </ResultsMessage>
            ) : (
              <div className="grid gap-8">
                <FunnelSteps result={data} />
                {search.breakdown ? (
                  <FunnelBreakdown
                    result={data}
                    propertyName={propertyLabel(search.breakdown)}
                  />
                ) : null}
              </div>
            )
          }
        </QueryResults>
      )}
    </AnalysisPage>
  )
}
