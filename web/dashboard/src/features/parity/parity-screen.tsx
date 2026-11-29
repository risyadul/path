import { ScrollRegion } from "@/components/scroll-region"
import { ResultsError } from "@/features/analysis/analysis-page"
import { formatDateTime, formatNumber } from "@/features/analysis/format"
import {
  fetchParity,
  PARITY_GATE_DAYS,
  type ParityEvent,
  type ParityReport,
} from "@/lib/api/parity"
import { cn } from "@/lib/utils"
import { useQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { TriangleAlertIcon } from "lucide-react"
import { DiffSparkline } from "./diff-sparkline"
import { formatDayShort, formatDiff, STATUS_LABEL, windowDays } from "./format"

export function ParityScreen({ projectId }: { projectId: string }) {
  const parity = useQuery({
    queryKey: ["parity", projectId, PARITY_GATE_DAYS],
    queryFn: ({ signal }) => fetchParity(projectId, { signal }),
  })

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <header className="px-6 pt-6 pb-4">
        <nav aria-label="Breadcrumb" className="mb-2 text-xs text-text-muted">
          <ol className="flex gap-1.5">
            <li>
              <Link to="/settings" className="hover:text-text hover:underline">
                Settings
              </Link>
            </li>
            <li aria-hidden="true">/</li>
            <li aria-current="page" className="text-text">
              Migration
            </li>
          </ol>
        </nav>
        <h1>Migration</h1>
        <p className="mt-1 max-w-2xl text-text-muted">
          Shadow-mode parity: daily counts of the same event names in Mixpanel
          and in Path. Mixpanel can be switched off once the top{" "}
          {parity.data?.top_n ?? 50} events stay within ±2% for{" "}
          {PARITY_GATE_DAYS} days in a row.
        </p>
      </header>
      {parity.isError && !parity.data ? (
        <div className="px-6">
          <ResultsError
            error={parity.error}
            onRetry={() => {
              void parity.refetch()
            }}
          />
        </div>
      ) : parity.isPending ? (
        <p className="px-6 text-text-muted">Loading parity…</p>
      ) : parity.data.window === null ? (
        <EmptyState projectId={projectId} />
      ) : (
        <ParityResults report={parity.data} />
      )}
    </div>
  )
}

const statusTone = {
  pass: "border-live bg-live-tint",
  fail: "border-danger bg-danger-tint",
  insufficient_data: "border-warning bg-warning-tint",
  stale: "border-warning bg-warning-tint",
} as const

const statusText = {
  pass: "text-live",
  fail: "text-danger",
  insufficient_data: "text-warning",
  stale: "text-warning",
} as const

function statusDetail(report: ParityReport): string {
  const tolerance = formatDiff(report.tolerance, false)
  switch (report.status) {
    case "pass":
      return `Every top event stayed within ±${tolerance} on each of the last ${String(report.required_days)} days.`
    case "fail": {
      const failing = report.events.filter((e) =>
        e.daily.some((d) => !d.within),
      ).length
      return `${String(failing)} of the top ${String(report.events.length)} events were outside ±${tolerance} on at least one day. The ${String(report.required_days)}-day count restarts after the last failing day.`
    }
    case "insufficient_data":
      return `No failures so far, but the gate needs ${String(report.required_days)} consecutive computed days.`
    case "stale":
      return `The parity job stopped writing rows, so the gate is not met until the job runs again and shows ${String(report.required_days)} passing days.`
  }
}

function GateBanner({
  report,
  days,
}: {
  report: ParityReport
  days: string[]
}) {
  const computed = new Set(
    report.events.flatMap((e) => e.daily.map((d) => d.day)),
  )
  const failing = new Set(
    report.events.flatMap((e) =>
      e.daily.filter((d) => !d.within).map((d) => d.day),
    ),
  )
  return (
    <section
      aria-labelledby="gate-heading"
      className={cn(
        "mx-6 grid gap-x-8 gap-y-4 border-l-4 px-5 py-4 md:grid-cols-[minmax(0,1fr)_auto]",
        statusTone[report.status],
      )}
    >
      <div>
        <h2
          id="gate-heading"
          className={cn(
            "text-lg font-semibold tracking-tight",
            statusText[report.status],
          )}
        >
          {STATUS_LABEL[report.status]}
        </h2>
        <p className="mt-1 max-w-xl">{statusDetail(report)}</p>
        {report.stale ? (
          <p className="mt-2 flex items-center gap-1.5 text-sm text-warning">
            <TriangleAlertIcon aria-hidden="true" className="size-3.5" />
            The parity job has not written new rows for more than 36 hours.
            Check that it is running.
          </p>
        ) : null}
      </div>
      <dl className="grid grid-cols-[auto_auto] content-start gap-x-6 gap-y-1 text-sm">
        <dt className="text-text-muted">Days collected</dt>
        <dd className="text-right font-mono">
          {report.days_collected}/{report.required_days}
        </dd>
        <dt className="text-text-muted">Passing streak</dt>
        <dd className="text-right font-mono">
          {report.passing_streak_days}/{report.required_days}
        </dd>
        <dt className="text-text-muted">Last computed</dt>
        <dd className="text-right font-mono text-xs leading-5">
          {report.last_computed_at
            ? formatDateTime(report.last_computed_at)
            : "–"}
        </dd>
      </dl>
      <ol aria-label="Days in the window" className="flex gap-1 md:col-span-2">
        {days.map((day) => {
          const state = dayState(day, computed, failing)
          const label = {
            missing: "not computed",
            fail: "outside tolerance",
            pass: "within tolerance",
          }[state]
          return (
            <li
              key={day}
              title={`${formatDayShort(day)}: ${label}`}
              className="flex flex-1 flex-col items-center gap-1"
            >
              <span
                className={cn(
                  "block h-2 w-full rounded-[1px]",
                  state === "pass" && "bg-live",
                  state === "fail" && "bg-danger",
                  state === "missing" && "border border-dashed border-border",
                )}
              />
              <span className="font-mono text-2xs text-text-muted max-sm:hidden">
                {day.slice(8)}
              </span>
              <span className="sr-only">
                {formatDayShort(day)}: {label}
              </span>
            </li>
          )
        })}
      </ol>
    </section>
  )
}

type DayState = "missing" | "fail" | "pass"

function dayState(
  day: string,
  computed: Set<string>,
  failing: Set<string>,
): DayState {
  if (!computed.has(day)) return "missing"
  if (failing.has(day)) return "fail"
  return "pass"
}

function EventStatus({ event }: { event: ParityEvent }) {
  if (event.within_tolerance) {
    return <span className="text-live">Within</span>
  }
  if (event.days_within < event.days_evaluated) {
    return <span className="font-medium text-danger">Outside</span>
  }
  return <span className="text-text-muted">Incomplete</span>
}

function EventRow({
  event,
  days,
  tolerance,
}: {
  event: ParityEvent
  days: string[]
  tolerance: number
}) {
  return (
    <tr className="shadow-[inset_0_-1px_0_var(--rule)] hover:bg-surface-hover">
      <td className="py-2 pr-3 pl-6 text-right font-mono text-xs text-text-subtle">
        {event.rank}
      </td>
      <th
        scope="row"
        className="max-w-72 truncate py-2 pr-4 text-left font-mono text-xs font-medium"
        title={event.event}
      >
        {event.event}
      </th>
      <td className="py-2 pr-4 text-right font-mono text-xs">
        {formatNumber(event.source_total)}
      </td>
      <td className="py-2 pr-4 text-right font-mono text-xs">
        {formatNumber(event.path_total)}
      </td>
      <td
        className={cn(
          "py-2 pr-4 text-right font-mono text-xs",
          event.max_abs_diff_ratio !== null &&
            event.max_abs_diff_ratio > tolerance &&
            "text-danger",
        )}
      >
        {event.max_abs_diff_ratio === null
          ? "–"
          : formatDiff(event.max_abs_diff_ratio, false)}
      </td>
      <td className="py-2 pr-4 text-right font-mono text-xs">
        {event.days_within}/{days.length}
      </td>
      <td className="py-1 pr-4">
        <DiffSparkline days={days} daily={event.daily} tolerance={tolerance} />
      </td>
      <td className="py-2 pr-6 text-xs">
        <EventStatus event={event} />
      </td>
    </tr>
  )
}

function ParityResults({ report }: { report: ParityReport }) {
  const days = windowDays(report.window)
  return (
    <div className="flex flex-col gap-8 pb-10">
      <GateBanner report={report} days={days} />
      <section aria-labelledby="events-heading">
        <div className="flex flex-wrap items-baseline justify-between gap-2 px-6 pb-2">
          <h2 id="events-heading" className="text-base font-semibold">
            Top {report.events.length} events by Mixpanel volume
          </h2>
          <p className="text-xs text-text-muted">
            {formatDayShort(report.window?.from ?? "")} –{" "}
            {formatDayShort(report.window?.to ?? "")} · Mixpanel project
            timezone · band shows ±{formatDiff(report.tolerance, false)}
          </p>
        </div>
        {report.events.length === 0 ? (
          <p className="px-6 text-text-muted">
            No event has Mixpanel counts in this window yet.
          </p>
        ) : (
          <ScrollRegion
            label="Parity by event"
            className="border-y border-rule-strong"
          >
            <table className="w-full min-w-[56rem] border-collapse">
              <caption className="sr-only">
                Daily Mixpanel and Path counts for the top events, with the
                largest daily difference and the days within tolerance.
              </caption>
              <thead>
                <tr className="text-2xs tracking-wide text-text-muted uppercase shadow-[inset_0_-1px_0_var(--rule-strong)]">
                  <th
                    scope="col"
                    className="py-2 pr-3 pl-6 text-right font-medium"
                  >
                    #
                  </th>
                  <th scope="col" className="py-2 pr-4 text-left font-medium">
                    Event
                  </th>
                  <th scope="col" className="py-2 pr-4 text-right font-medium">
                    Mixpanel
                  </th>
                  <th scope="col" className="py-2 pr-4 text-right font-medium">
                    Path
                  </th>
                  <th scope="col" className="py-2 pr-4 text-right font-medium">
                    Max diff
                  </th>
                  <th scope="col" className="py-2 pr-4 text-right font-medium">
                    Days within
                  </th>
                  <th scope="col" className="py-2 pr-4 text-left font-medium">
                    Daily diff
                  </th>
                  <th scope="col" className="py-2 pr-6 text-left font-medium">
                    Status
                  </th>
                </tr>
              </thead>
              <tbody>
                {report.events.map((event) => (
                  <EventRow
                    key={event.event}
                    event={event}
                    days={days}
                    tolerance={report.tolerance}
                  />
                ))}
              </tbody>
            </table>
          </ScrollRegion>
        )}
      </section>
      <section aria-labelledby="names-heading" className="px-6">
        <h2 id="names-heading" className="text-base font-semibold">
          Names seen on one side only
        </h2>
        <p className="mt-1 max-w-2xl text-sm text-text-muted">
          Usually a renamed event, a typo in the dual-write call, or an event
          that is not dual-written yet. Counts cover the whole window.
        </p>
        <div className="mt-3 grid gap-6 md:grid-cols-2">
          <NameList
            title="Only in Mixpanel"
            names={report.source_only}
            empty="Every Mixpanel event also reached Path."
          />
          <NameList
            title="Only in Path"
            names={report.path_only}
            empty="Every Path event also exists in Mixpanel."
          />
        </div>
      </section>
    </div>
  )
}

function NameList({
  title,
  names,
  empty,
}: {
  title: string
  names: ParityReport["path_only"]
  empty: string
}) {
  const headingId = `names-${title.toLowerCase().replaceAll(" ", "-")}`
  return (
    <div>
      <h3
        id={headingId}
        className="border-b border-rule-strong pb-1 text-xs font-medium tracking-wide text-text-muted uppercase"
      >
        {title} <span className="font-mono">({names.length})</span>
      </h3>
      {names.length === 0 ? (
        <p className="py-2 text-sm text-text-muted">{empty}</p>
      ) : (
        <ul aria-labelledby={headingId} className="max-h-72 overflow-y-auto">
          {names.map((name) => (
            <li
              key={name.event}
              className="flex justify-between gap-4 py-1.5 font-mono text-xs shadow-[inset_0_-1px_0_var(--rule)]"
            >
              <span className="truncate" title={name.event}>
                {name.event}
              </span>
              <span className="text-text-muted">
                {formatNumber(name.count)}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function EmptyState({ projectId }: { projectId: string }) {
  return (
    <section
      aria-labelledby="empty-heading"
      className="mx-6 max-w-2xl border border-dashed border-rule-strong px-5 py-5"
    >
      <h2 id="empty-heading" className="text-base font-semibold">
        No parity data yet
      </h2>
      <p className="mt-1 text-text-muted">
        The parity job compares Mixpanel&apos;s daily counts with Path&apos;s
        once a day. It is off by default. To start it on the Path server:
      </p>
      <ol className="mt-3 list-decimal space-y-2 pl-5 text-sm">
        <li>
          Create a Mixpanel service account with access to the project, then set{" "}
          <Code>PATH_MIXPANEL_PROJECT_ID</Code>,{" "}
          <Code>PATH_MIXPANEL_SERVICE_ACCOUNT_USER</Code> and{" "}
          <Code>PATH_MIXPANEL_SERVICE_ACCOUNT_SECRET</Code> in{" "}
          <Code>deploy/.env</Code>.
        </li>
        <li>
          Set <Code>PATH_MIXPANEL_TIMEZONE</Code> to the Mixpanel project&apos;s
          timezone and <Code>PATH_PARITY_PROJECT_ID</Code> to this
          project&apos;s ID, <Code>{projectId}</Code>. Optionally limit Path
          events to the dual-write build with <Code>PATH_PARITY_APP_ID</Code>.
        </li>
        <li>
          Run <Code>docker compose --profile parity up -d parity</Code>. The
          first rows appear a few minutes later.
        </li>
      </ol>
      <p className="mt-3 text-sm text-text-muted">
        The full procedure is in <Code>docs/cutover.md</Code>.
      </p>
    </section>
  )
}

function Code({ children }: { children: string }) {
  return (
    <code className="rounded-xs bg-surface-sunken px-1 py-px font-mono text-xs break-all">
      {children}
    </code>
  )
}
