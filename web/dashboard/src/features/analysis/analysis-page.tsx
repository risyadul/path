import { Button } from "@/components/ui/button"
import { ApiError, isApiErrorStatus } from "@/lib/api"
import { cn } from "@/lib/utils"
import type { UseQueryResult } from "@tanstack/react-query"
import { TriangleAlertIcon } from "lucide-react"
import { useEffect, type ReactNode } from "react"

/**
 * Layout shared by the analysis screens: title and saved-report actions,
 * the query bar, then a builder column beside the results.
 */
export function AnalysisPage({
  title,
  description,
  actions,
  queryBar,
  builder,
  busy,
  children,
}: {
  title: string
  description: ReactNode
  actions?: ReactNode
  queryBar: ReactNode
  builder: ReactNode
  busy: boolean
  children: ReactNode
}) {
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="flex flex-wrap items-end justify-between gap-4 px-6 pt-6 pb-4">
        <div className="min-w-0">
          <h1>{title}</h1>
          <div className="mt-1 text-text-muted">{description}</div>
        </div>
        {actions}
      </header>
      {queryBar}
      <div className="min-h-0 flex-1 overflow-auto lg:grid lg:grid-cols-[21rem_minmax(0,1fr)] lg:overflow-hidden">
        <section
          aria-label={`${title} setup`}
          className="border-rule max-lg:border-b lg:overflow-y-auto lg:border-r"
        >
          {builder}
        </section>
        <section
          aria-label={`${title} results`}
          aria-busy={busy}
          className="relative min-w-0 lg:overflow-y-auto"
        >
          {busy ? (
            <div
              aria-hidden="true"
              className="pointer-events-none absolute inset-x-0 top-0 h-0.5 overflow-hidden"
            >
              <div className="animate-progress h-full w-1/3 bg-focus" />
            </div>
          ) : null}
          <div className="px-6 py-5">{children}</div>
        </section>
      </div>
    </div>
  )
}

/** A numbered builder block, echoing the numbered navigation rail. */
export function BuilderSection({
  index,
  title,
  titleId,
  aside,
  children,
}: {
  index: number
  title: string
  titleId?: string
  aside?: ReactNode
  children: ReactNode
}) {
  return (
    <div className="border-b border-rule px-6 py-4 last:border-b-0">
      <div className="mb-3 flex items-center gap-2">
        <span
          aria-hidden="true"
          className="font-mono text-2xs text-text-subtle"
        >
          {String(index).padStart(2, "0")}
        </span>
        <h2 id={titleId} className="caps flex-1 text-text">
          {title}
        </h2>
        {aside}
      </div>
      {children}
    </div>
  )
}

export function ResultsMessage({
  title,
  children,
  className,
}: {
  title: string
  children?: ReactNode
  className?: string
}) {
  return (
    <div className={cn("max-w-[34rem] py-8", className)}>
      <h2 className="text-md font-semibold">{title}</h2>
      {children ? <div className="mt-1 text-text-muted">{children}</div> : null}
    </div>
  )
}

const TOO_EXPENSIVE_TEXT =
  "The query needed too much time or memory. Narrow the date range, filters or breakdown."

function errorText(error: unknown, tooExpensiveText: string): string {
  if (isApiErrorStatus(error, 422)) return tooExpensiveText
  if (error instanceof ApiError) {
    if (error.details.kind === "network") {
      return "Can't reach Path. Check your connection and try again."
    }
    if (error.details.kind === "timeout") {
      return "The query took too long. Try a shorter date range or fewer filters."
    }
    if (error.details.kind === "http" && error.details.status === 400) {
      return "Path couldn't run this query. Check the events and filters, then try again."
    }
  }
  return "Something went wrong on our side. Try again in a moment."
}

export function ResultsError({
  error,
  onRetry,
  tooExpensiveText = TOO_EXPENSIVE_TEXT,
}: {
  error: unknown
  onRetry: () => void
  /** What to say when the query hit the API's time or memory cap (HTTP 422). */
  tooExpensiveText?: string
}) {
  return (
    <div
      role="alert"
      className="flex items-start gap-3 rounded-sm border border-rule bg-danger-tint px-4 py-3"
    >
      <TriangleAlertIcon
        aria-hidden="true"
        className="mt-0.5 size-4 shrink-0 text-danger"
      />
      <p className="flex-1">
        <strong className="font-medium">Couldn&apos;t load results.</strong>{" "}
        {errorText(error, tooExpensiveText)}
      </p>
      <Button variant="outline" size="sm" onClick={onRetry}>
        Try again
      </Button>
    </div>
  )
}

/**
 * The states every analysis query goes through: an error with a retry when
 * there is nothing to show, a loading note, then the results. Earlier
 * results stay on screen while a changed query loads.
 */
export function QueryResults<T>({
  query,
  children,
}: {
  query: Pick<UseQueryResult<T>, "data" | "isError" | "error" | "refetch">
  children: (data: T) => ReactNode
}) {
  if (query.data !== undefined) return children(query.data)
  if (query.isError) {
    return (
      <ResultsError
        error={query.error}
        onRetry={() => {
          void query.refetch()
        }}
      />
    )
  }
  return <p className="py-8 text-text-muted">Loading results…</p>
}

/** ⌘/Ctrl+Enter runs the query again from anywhere on the page. */
export function useRunShortcut(run: () => void) {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Enter" || !(event.metaKey || event.ctrlKey)) return
      event.preventDefault()
      run()
    }
    document.addEventListener("keydown", onKeyDown)
    return () => {
      document.removeEventListener("keydown", onKeyDown)
    }
  }, [run])
}
