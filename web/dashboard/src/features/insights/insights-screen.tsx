import { NativeSelect } from "@/components/native-select"
import { Button } from "@/components/ui/button"
import {
  AnalysisPage,
  BuilderSection,
  QueryResults,
  ResultsMessage,
  useRunShortcut,
} from "@/features/analysis/analysis-page"
import { EventPicker } from "@/features/pickers/event-picker"
import {
  rawEventOf,
  refKey,
  withRef,
  type EventRef,
} from "@/features/pickers/event-ref"
import { BreakdownPicker } from "@/features/pickers/property-picker"
import { FilterBar } from "@/features/query/filter-bar"
import { dropEmptyFilters } from "@/features/query/query-search"
import {
  formatRange,
  resolveRange,
  todayUtc,
} from "@/features/query/date-range"
import { QueryBar } from "@/features/query/query-bar"
import { SavedReports } from "@/features/reports/saved-reports"
import { fetchInsights, type Measure } from "@/lib/api/analysis"
import { keepPreviousData, skipToken, useQuery } from "@tanstack/react-query"
import { PlusIcon, XIcon } from "lucide-react"
import { useCallback, useMemo, useState } from "react"
import {
  MAX_SERIES,
  MEASURES,
  validateInsightsSearch,
  type InsightsSearch,
  type SeriesQuery,
} from "./insights-search"
import { InsightsResults } from "./insights-results"
import { buildInsightsRequest } from "./request"
import { buildRows, MEASURE_LABELS, SERIES_LETTERS } from "./rows"

type Props = {
  projectId: string
  search: InsightsSearch
  onSearchChange: (search: InsightsSearch) => void
}

function SeriesEditor({
  projectId,
  series,
  onChange,
}: {
  projectId: string
  series: readonly SeriesQuery[]
  onChange: (series: SeriesQuery[]) => void
}) {
  const update = (
    index: number,
    patch: Partial<Omit<SeriesQuery, "event" | "defined">>,
  ) => {
    onChange(
      series.map((item, i) => {
        if (i !== index) return item
        return dropEmptyFilters({ ...item, ...patch })
      }),
    )
  }
  const replaceRef = (index: number, ref: EventRef) => {
    onChange(series.map((item, i) => (i === index ? withRef(item, ref) : item)))
  }

  return (
    <div className="grid gap-3">
      {series.length > 0 ? (
        <ol className="grid gap-3">
          {series.map((item, index) => {
            const letter = SERIES_LETTERS[index] ?? "?"
            return (
              <li
                key={`${letter}:${refKey(item)}`}
                className="grid grid-cols-[1.25rem_minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1.5"
              >
                <span
                  aria-hidden="true"
                  className="font-mono text-xs font-medium text-text-muted"
                >
                  {letter}
                </span>
                <EventPicker
                  projectId={projectId}
                  label={`Series ${letter} event`}
                  value={item}
                  onChange={(ref) => {
                    replaceRef(index, ref)
                  }}
                />
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={`Remove series ${letter}`}
                  title="Remove series"
                  onClick={() => {
                    onChange(series.filter((_, i) => i !== index))
                  }}
                >
                  <XIcon />
                </Button>
                <NativeSelect
                  aria-label={`Series ${letter} measure`}
                  className="col-start-2"
                  value={item.measure}
                  onChange={(event) => {
                    update(index, { measure: event.target.value as Measure })
                  }}
                >
                  {MEASURES.map((measure) => (
                    <option key={measure} value={measure}>
                      {MEASURE_LABELS[measure]}
                    </option>
                  ))}
                </NativeSelect>
                <FilterBar
                  className="col-start-2"
                  projectId={projectId}
                  event={rawEventOf(item)}
                  scope={`series ${letter}`}
                  addLabel="Filter"
                  filters={item.filters ?? []}
                  onChange={(filters) => {
                    update(index, { filters })
                  }}
                />
              </li>
            )
          })}
        </ol>
      ) : null}
      {series.length < MAX_SERIES ? (
        <EventPicker
          projectId={projectId}
          label={series.length === 0 ? "First event" : "Add series"}
          value={null}
          className={
            series.length === 0
              ? undefined
              : "h-7 w-auto justify-self-start border-dashed border-rule-strong bg-transparent text-xs text-text-muted"
          }
          onChange={(ref) => {
            onChange([...series, { ...ref, measure: "total" }])
          }}
        >
          {series.length === 0 ? (
            <span className="text-text-subtle">Choose an event</span>
          ) : (
            <>
              <PlusIcon aria-hidden="true" className="size-3" />
              Add series
            </>
          )}
        </EventPicker>
      ) : (
        <p className="text-xs text-text-muted">
          Up to {MAX_SERIES} series per chart.
        </p>
      )}
    </div>
  )
}

export function InsightsScreen({ projectId, search, onSearchChange }: Props) {
  const [today] = useState(() => todayUtc())
  const request = useMemo(
    () => buildInsightsRequest(search, today),
    [search, today],
  )
  const result = useQuery({
    queryKey: ["insights", projectId, request],
    queryFn: request
      ? ({ signal }) => fetchInsights(projectId, request, signal)
      : skipToken,
    placeholderData: keepPreviousData,
  })
  const { refetch } = result
  useRunShortcut(useCallback(() => void refetch(), [refetch]))

  const series = search.series ?? []
  const change = (patch: Partial<InsightsSearch>) => {
    onSearchChange({ ...search, ...patch })
  }

  const rows = useMemo(
    () =>
      result.data
        ? buildRows(result.data, series, search.breakdown !== undefined)
        : [],
    // The rows belong to the response; `series` only names them.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [result.data],
  )
  const range = resolveRange(search, today)

  return (
    <AnalysisPage
      title="Insights"
      description="How often events happen over time, and who does them."
      busy={result.isFetching}
      actions={
        <SavedReports
          projectId={projectId}
          kind="insights"
          search={search}
          normalize={validateInsightsSearch}
          canSave={series.length > 0}
          emptyReason="Choose an event before saving"
          onOpen={onSearchChange}
        />
      }
      queryBar={
        <QueryBar
          projectId={projectId}
          query={search}
          today={today}
          granularity
          compare
          onChange={change}
        />
      }
      builder={
        <>
          <BuilderSection
            index={1}
            title="Series"
            aside={
              <span className="font-mono text-2xs text-text-subtle">
                {series.length}/{MAX_SERIES}
              </span>
            }
          >
            <SeriesEditor
              projectId={projectId}
              series={series}
              onChange={(next) => {
                change({ series: next.length > 0 ? next : undefined })
              }}
            />
          </BuilderSection>
          <BuilderSection index={2} title="Breakdown">
            <BreakdownPicker
              projectId={projectId}
              value={search.breakdown}
              onChange={(breakdown) => {
                change({ breakdown })
              }}
            />
            <p className="mt-2 text-xs text-text-muted">
              Splits each series by its top 10 values; the rest are grouped as
              “Other values”.
            </p>
          </BuilderSection>
        </>
      }
    >
      {request === null ? (
        <ResultsMessage title="Choose an event to see how often it happens">
          <p>
            Pick an event under Series. Add up to {MAX_SERIES} to compare them,
            switch between total events and unique users, or break the numbers
            down by a property such as app version.
          </p>
        </ResultsMessage>
      ) : (
        <QueryResults query={result}>
          {() => (
            <InsightsResults
              rows={rows}
              chart={search.chart ?? "line"}
              onChartChange={(chart) => {
                change({ chart })
              }}
              granularity={request.granularity}
              rangeText={formatRange(range)}
              compare={request.compare}
            />
          )}
        </QueryResults>
      )}
    </AnalysisPage>
  )
}
