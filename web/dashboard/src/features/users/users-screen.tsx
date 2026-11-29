import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { ResultsError } from "@/features/analysis/analysis-page"
import {
  formatDateTime,
  formatNumber,
  loadMoreLabel,
} from "@/features/analysis/format"
import { shortId } from "@/features/live/format"
import { useDebouncedValue } from "@/hooks/use-debounced-value"
import { fetchPersons, type PersonSummary } from "@/lib/api/persons"
import { cn } from "@/lib/utils"
import { useInfiniteQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { useVirtualizer } from "@tanstack/react-virtual"
import { ChevronRightIcon, SearchIcon } from "lucide-react"
import { useEffect, useRef, useState, type KeyboardEvent } from "react"
import { MAX_USERS_QUERY_LENGTH, type UsersSearch } from "./users-search"

const ROW_HEIGHT = 40
const PREFETCH_ROWS = 15

const ROW_GRID =
  "grid items-center gap-x-4 px-6 grid-cols-[minmax(0,1fr)_5rem_1rem] md:grid-cols-[minmax(0,1.4fr)_minmax(9rem,0.8fr)_minmax(9rem,0.8fr)_6rem_1rem]"

export function personName(
  person: Pick<PersonSummary, "user_id" | "person_id">,
) {
  return person.user_id ?? `Anonymous ${shortId(person.person_id)}`
}

function PersonRow({
  person,
  index,
  onKeyDown,
}: {
  person: PersonSummary
  index: number
  onKeyDown: (event: KeyboardEvent<HTMLAnchorElement>) => void
}) {
  return (
    <Link
      to="/users/$userId"
      params={{ userId: person.person_id }}
      data-row-index={index}
      onKeyDown={onKeyDown}
      className={cn(
        ROW_GRID,
        "group h-10 shadow-[inset_0_-1px_0_var(--rule)] transition-colors duration-(--duration-fast) ease-out hover:bg-surface-hover focus-visible:-outline-offset-2",
      )}
    >
      <span className="min-w-0 truncate">
        {person.user_id ? (
          <span className="font-mono font-medium">{person.user_id}</span>
        ) : (
          <span className="font-mono text-text-muted">
            Anonymous{" "}
            <span className="text-xs text-text-subtle">
              {shortId(person.person_id)}
            </span>
          </span>
        )}
      </span>
      <span className="text-xs text-text-muted max-md:hidden">
        {formatDateTime(person.first_seen)}
      </span>
      <span className="text-xs max-md:hidden">
        {formatDateTime(person.last_seen)}
      </span>
      <span className="text-right font-mono text-xs">
        {formatNumber(person.event_count)}
      </span>
      <ChevronRightIcon
        aria-hidden="true"
        className="size-3.5 text-text-subtle transition-transform duration-(--duration-fast) group-hover:translate-x-0.5 group-hover:text-text"
      />
    </Link>
  )
}

export function UsersScreen({
  projectId,
  search,
  onSearchChange,
}: {
  projectId: string
  search: UsersSearch
  onSearchChange: (search: UsersSearch) => void
}) {
  const [draft, setDraft] = useState(search.q ?? "")
  const debounced = useDebouncedValue(draft.trim(), 250)
  const query = search.q ?? ""
  // Follow URL changes made elsewhere (back button, a shared link).
  const [syncedQuery, setSyncedQuery] = useState(query)
  if (query !== syncedQuery) {
    setSyncedQuery(query)
    if (query !== debounced) setDraft(query)
  }

  // Write the typed search to the URL once typing pauses.
  useEffect(() => {
    if (debounced !== query) {
      onSearchChange({ q: debounced === "" ? undefined : debounced })
    }
    // Only typing should trigger a write; `query` follows from it.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [debounced])

  const persons = useInfiniteQuery({
    queryKey: ["persons", projectId, query],
    queryFn: ({ pageParam, signal }) =>
      fetchPersons(projectId, { search: query, cursor: pageParam, signal }),
    initialPageParam: null as string | null,
    getNextPageParam: (page) => page.next_cursor,
  })
  const rows = persons.data?.pages.flatMap((page) => page.persons) ?? []

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="flex flex-wrap items-end justify-between gap-4 px-6 pt-6 pb-4">
        <div>
          <h1>Users</h1>
          <p className="mt-1 text-text-muted">
            Everyone who used your apps, most recently active first.
          </p>
        </div>
      </header>
      <div
        role="search"
        className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-rule-strong px-6 pb-3"
      >
        <div className="relative w-full sm:w-80">
          <SearchIcon
            aria-hidden="true"
            className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-text-muted"
          />
          <label htmlFor="users-search" className="sr-only">
            Search by user ID or device ID
          </label>
          <Input
            id="users-search"
            type="search"
            autoComplete="off"
            spellCheck={false}
            placeholder="Search by user ID or device ID"
            className="pl-8 font-mono text-xs md:text-xs"
            value={draft}
            maxLength={MAX_USERS_QUERY_LENGTH}
            onChange={(event) => {
              setDraft(event.target.value)
            }}
            onKeyDown={(event) => {
              if (event.key === "Escape" && draft !== "") {
                event.preventDefault()
                setDraft("")
              }
            }}
          />
        </div>
        <p className="text-xs text-text-muted">
          Matches the start of a user ID, or a whole device ID.
        </p>
      </div>
      {persons.isError && rows.length === 0 ? (
        <div className="px-6 py-5">
          <ResultsError
            error={persons.error}
            tooExpensiveText="This project has too many people to list them all yet. Search for a user ID or device ID instead."
            onRetry={() => {
              void persons.refetch()
            }}
          />
        </div>
      ) : persons.isPending ? (
        <p className="px-6 py-4 text-text-muted">Loading people…</p>
      ) : rows.length === 0 ? (
        <div className="px-6 py-8 text-text-muted">
          {query ? (
            <p>
              <strong className="font-medium text-text">
                Nobody matches “{query}”.
              </strong>{" "}
              Check the ID, or search for the start of a user ID.
            </p>
          ) : (
            <p>
              <strong className="font-medium text-text">No users yet.</strong>{" "}
              People appear here after your apps send their first event.
            </p>
          )}
        </div>
      ) : (
        <PersonList
          rows={rows}
          hasMore={persons.hasNextPage}
          loadingMore={persons.isFetchingNextPage}
          loadMoreFailed={persons.isFetchNextPageError}
          onLoadMore={() => {
            void persons.fetchNextPage()
          }}
        />
      )}
    </div>
  )
}

function PersonList({
  rows,
  hasMore,
  loadingMore,
  loadMoreFailed,
  onLoadMore,
}: {
  rows: readonly PersonSummary[]
  hasMore: boolean
  loadingMore: boolean
  loadMoreFailed: boolean
  onLoadMore: () => void
}) {
  const scrollRef = useRef<HTMLDivElement>(null)
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => ROW_HEIGHT,
    getItemKey: (index) => rows[index]?.person_id ?? index,
    overscan: 12,
  })
  const items = virtualizer.getVirtualItems()
  const lastIndex = items.at(-1)?.index ?? 0

  // Fetch the next page shortly before the reader reaches the end.
  useEffect(() => {
    if (
      hasMore &&
      !loadingMore &&
      !loadMoreFailed &&
      lastIndex >= rows.length - PREFETCH_ROWS
    ) {
      onLoadMore()
    }
  }, [hasMore, loadingMore, loadMoreFailed, lastIndex, rows.length, onLoadMore])

  const focusRow = (index: number) => {
    const target = Math.max(0, Math.min(rows.length - 1, index))
    virtualizer.scrollToIndex(target, { align: "auto" })
    requestAnimationFrame(() => {
      scrollRef.current
        ?.querySelector<HTMLElement>(`[data-row-index="${String(target)}"]`)
        ?.focus()
    })
  }

  const onRowKeyDown = (event: KeyboardEvent<HTMLAnchorElement>) => {
    const index = Number(event.currentTarget.dataset.rowIndex)
    const moves: Partial<Record<string, number>> = {
      ArrowDown: index + 1,
      ArrowUp: index - 1,
      Home: 0,
      End: rows.length - 1,
    }
    const next = moves[event.key]
    if (next === undefined) return
    event.preventDefault()
    focusRow(next)
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div
        aria-hidden="true"
        className={cn(ROW_GRID, "caps h-8 shrink-0 border-b border-rule")}
      >
        <span>User</span>
        <span className="max-md:hidden">First seen</span>
        <span className="max-md:hidden">Last seen</span>
        <span className="text-right">Events</span>
        <span />
      </div>
      <div
        ref={scrollRef}
        data-testid="person-scroller"
        className="min-h-0 flex-1 overflow-auto overscroll-contain"
      >
        <ul
          aria-label="Users, most recently active first"
          className="relative"
          style={{ height: virtualizer.getTotalSize() }}
        >
          {items.map((item) => {
            const person = rows[item.index]
            if (!person) return null
            return (
              <li
                key={item.key}
                data-index={item.index}
                className="absolute inset-x-0 top-0"
                style={{ transform: `translateY(${String(item.start)}px)` }}
              >
                <PersonRow
                  person={person}
                  index={item.index}
                  onKeyDown={onRowKeyDown}
                />
              </li>
            )
          })}
        </ul>
        <div className="flex items-center justify-between gap-4 px-6 py-3 text-xs text-text-muted">
          <span>
            {formatNumber(rows.length)}{" "}
            {rows.length === 1 ? "person" : "people"}
            {hasMore ? " loaded" : ""}
          </span>
          {hasMore ? (
            <Button
              variant="outline"
              size="sm"
              disabled={loadingMore}
              onClick={onLoadMore}
            >
              {loadMoreLabel(
                { loading: loadingMore, failed: loadMoreFailed },
                "Load more",
              )}
            </Button>
          ) : null}
        </div>
      </div>
    </div>
  )
}
