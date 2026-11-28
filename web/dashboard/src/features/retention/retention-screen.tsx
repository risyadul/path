import { NativeSelect } from "@/components/native-select"
import { SegmentedControl } from "@/components/segmented-control"
import { Button } from "@/components/ui/button"
import {
  AnalysisPage,
  BuilderSection,
  QueryResults,
  ResultsMessage,
  useRunShortcut,
} from "@/features/analysis/analysis-page"
import {
  EventPicker,
  useDefinedEventNames,
} from "@/features/pickers/event-picker"
import { refLabel } from "@/features/pickers/event-ref"
import { todayUtc } from "@/features/query/date-range"
import { QueryBar } from "@/features/query/query-bar"
import { SavedReports } from "@/features/reports/saved-reports"
import { fetchRetention } from "@/lib/api/analysis"
import { keepPreviousData, skipToken, useQuery } from "@tanstack/react-query"
import { useCallback, useMemo, useState } from "react"
import { CohortTable, HeatLegend } from "./cohort-table"
import { buildRetentionRequest } from "./request"
import {
  PERIOD_COUNTS,
  periodsOf,
  retentionRef,
  retentionValue,
  validateRetentionSearch,
  type RetentionPeriod,
  type RetentionSearch,
} from "./retention-search"

export function RetentionScreen({
  projectId,
  search,
  onSearchChange,
}: {
  projectId: string
  search: RetentionSearch
  onSearchChange: (search: RetentionSearch) => void
}) {
  const [today] = useState(() => todayUtc())
  const [shaded, setShaded] = useState(true)
  const request = useMemo(
    () => buildRetentionRequest(search, today),
    [search, today],
  )
  const result = useQuery({
    queryKey: ["retention", projectId, request],
    queryFn: request
      ? ({ signal }) => fetchRetention(projectId, request, signal)
      : skipToken,
    placeholderData: keepPreviousData,
  })
  const { refetch } = result
  useRunShortcut(useCallback(() => void refetch(), [refetch]))

  const definedNames = useDefinedEventNames(projectId)
  const startRef =
    search.start === undefined ? null : retentionRef(search.start)
  const returnRef =
    search.return === undefined ? null : retentionRef(search.return)
  const period: RetentionPeriod = search.period ?? "day"
  const periods = periodsOf(search)
  const change = (patch: Partial<RetentionSearch>) => {
    onSearchChange({ ...search, ...patch })
  }
  const unit = period === "day" ? "days" : "weeks"

  return (
    <AnalysisPage
      title="Retention"
      description="Whether people come back after their first visit."
      busy={result.isFetching}
      actions={
        <SavedReports
          projectId={projectId}
          kind="retention"
          search={search}
          normalize={validateRetentionSearch}
          canSave={request !== null}
          emptyReason="Choose both events before saving"
          onOpen={onSearchChange}
        />
      }
      queryBar={
        <QueryBar
          projectId={projectId}
          query={search}
          today={today}
          rangeLabel="First did the start event in"
          onChange={change}
        />
      }
      builder={
        <>
          <BuilderSection index={1} title="Start event">
            <EventPicker
              projectId={projectId}
              label="Start event"
              value={startRef}
              onChange={(ref) => {
                change({ start: retentionValue(ref) })
              }}
            />
            <p className="mt-2 text-xs text-text-muted">
              Each person joins the cohort of the {period} they first did this.
            </p>
          </BuilderSection>
          <BuilderSection index={2} title="Return event">
            <EventPicker
              projectId={projectId}
              label="Return event"
              value={returnRef}
              onChange={(ref) => {
                change({ return: retentionValue(ref) })
              }}
            />
            {search.start && !search.return ? (
              <Button
                variant="link"
                size="xs"
                className="mt-2"
                onClick={() => {
                  change({ return: search.start })
                }}
              >
                Use the start event
              </Button>
            ) : (
              <p className="mt-2 text-xs text-text-muted">
                Counts as coming back when they do this in a later {period}.
              </p>
            )}
          </BuilderSection>
          <BuilderSection index={3} title="Measure by">
            <div className="flex flex-wrap items-center gap-2">
              <SegmentedControl
                label="Bucket size"
                value={period}
                options={[
                  { value: "day", label: "Day" },
                  { value: "week", label: "Week" },
                ]}
                onChange={(next) => {
                  change({ period: next, periods: undefined })
                }}
              />
              <NativeSelect
                aria-label="Number of periods"
                value={periods}
                onChange={(event) => {
                  change({ periods: Number(event.target.value) })
                }}
              >
                {PERIOD_COUNTS[period].map((count) => (
                  <option key={count} value={count}>
                    {count} {unit}
                  </option>
                ))}
              </NativeSelect>
            </div>
          </BuilderSection>
        </>
      }
    >
      {request === null ? (
        <ResultsMessage title="Choose a start and a return event">
          <p>
            For example, start with <em>Signed Up</em> and return with{" "}
            <em>Order Created</em> to see how many new people order again in the
            days or weeks that follow.
          </p>
        </ResultsMessage>
      ) : (
        <QueryResults query={result}>
          {(data) =>
            data.cohorts.length === 0 ? (
              <ResultsMessage title="Nobody did the start event in this range">
                <p>Try a longer range, or check the start event and filters.</p>
              </ResultsMessage>
            ) : (
              <div className="grid gap-3">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <p className="text-xs text-text-muted">
                    Percent of each cohort that did{" "}
                    <span className="font-mono text-text">
                      {returnRef ? refLabel(returnRef, definedNames) : ""}
                    </span>{" "}
                    in each {period} after first doing{" "}
                    <span className="font-mono text-text">
                      {startRef ? refLabel(startRef, definedNames) : ""}
                    </span>
                    .
                  </p>
                  <div className="flex items-center gap-3">
                    {shaded ? <HeatLegend /> : null}
                    <Button
                      variant="outline"
                      size="sm"
                      aria-pressed={shaded}
                      onClick={() => {
                        setShaded((value) => !value)
                      }}
                      className="aria-pressed:border-text"
                    >
                      Shading
                    </Button>
                  </div>
                </div>
                <CohortTable
                  cohorts={data.cohorts}
                  period={request.period}
                  periods={request.periods}
                  shaded={shaded}
                />
              </div>
            )
          }
        </QueryResults>
      )}
    </AnalysisPage>
  )
}
