import { Button } from "@/components/ui/button"
import { ResultsError } from "@/features/analysis/analysis-page"
import {
  formatDateTime,
  formatNumber,
  loadMoreLabel,
} from "@/features/analysis/format"
import { CopyButton } from "@/features/live/copy-button"
import { EventList, EventListHeader } from "@/features/live/event-list"
import { isApiErrorStatus } from "@/lib/api"
import {
  fetchPerson,
  fetchPersonEvents,
  type Person,
  type PersonEventsPage,
} from "@/lib/api/persons"
import type { PathEvent } from "@/lib/api/schemas"
import {
  useInfiniteQuery,
  useQuery,
  type InfiniteData,
  type UseInfiniteQueryResult,
} from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { ArrowLeftIcon, PlayIcon } from "lucide-react"
import { useMemo, type ReactNode } from "react"
import { personName } from "./users-screen"

const NO_FRESH: ReadonlySet<string> = new Set()

function display(value: unknown): string {
  if (typeof value === "string") return value
  if (typeof value === "number" || typeof value === "boolean") {
    return String(value)
  }
  return JSON.stringify(value)
}

/** Flattens nested context (`{app: {version}}`) to `app version` rows. */
export function flattenEntries(
  value: Record<string, unknown> | null | undefined,
  prefix = "",
): [string, string][] {
  if (!value) return []
  return Object.entries(value).flatMap(([key, item]): [string, string][] => {
    const label = prefix ? `${prefix} ${key}` : key
    if (item !== null && typeof item === "object" && !Array.isArray(item)) {
      return flattenEntries(item as Record<string, unknown>, label)
    }
    if (item === null || item === undefined || item === "") return []
    return [[label, display(item)]]
  })
}

function ProfileSection({
  title,
  children,
}: {
  title: string
  children: ReactNode
}) {
  return (
    <section className="min-w-0">
      <h2 className="caps mb-1 border-b border-rule-strong pb-1">{title}</h2>
      {children}
    </section>
  )
}

function Rows({
  entries,
}: {
  entries: readonly (readonly [string, ReactNode])[]
}) {
  if (entries.length === 0) {
    return <p className="py-1 text-xs text-text-subtle italic">None sent</p>
  }
  return (
    <dl className="grid grid-cols-[minmax(6rem,auto)_1fr] gap-x-4 text-xs">
      {entries.map(([key, value]) => (
        <div key={key} className="contents">
          <dt className="border-b border-rule py-1 text-text-muted">{key}</dt>
          <dd className="min-w-0 border-b border-rule py-1 font-mono [overflow-wrap:anywhere]">
            {value}
          </dd>
        </div>
      ))}
    </dl>
  )
}

function Profile({ person }: { person: Person }) {
  return (
    <div className="grid gap-5">
      <ProfileSection title="Identity">
        <Rows
          entries={[
            ["user ID", person.user_id ?? "Not identified yet"],
            [
              "person ID",
              <span key="person" className="inline-flex items-center gap-1">
                {person.person_id}
                <CopyButton value={person.person_id} label="Copy person ID" />
              </span>,
            ],
            [
              person.anonymous_ids.length === 1 ? "device ID" : "device IDs",
              <ul key="devices" className="grid gap-0.5">
                {person.anonymous_ids.map((id) => (
                  <li key={id} className="flex items-center gap-1">
                    <span className="min-w-0 [overflow-wrap:anywhere]">
                      {id}
                    </span>
                    <CopyButton value={id} label={`Copy device ID ${id}`} />
                  </li>
                ))}
              </ul>,
            ],
          ]}
        />
      </ProfileSection>
      <ProfileSection title="Activity">
        <Rows
          entries={[
            ["first seen", formatDateTime(person.first_seen)],
            ["last seen", formatDateTime(person.last_seen)],
            ["events", formatNumber(person.event_count)],
          ]}
        />
      </ProfileSection>
      <ProfileSection title="Last device & app">
        <Rows entries={flattenEntries(person.last_context)} />
      </ProfileSection>
      <ProfileSection title="Properties">
        <Rows entries={flattenEntries(person.properties)} />
      </ProfileSection>
    </div>
  )
}

function Activity({
  events,
  stream,
  totalEvents,
}: {
  events: UseInfiniteQueryResult<InfiniteData<PersonEventsPage>>
  stream: readonly PathEvent[]
  totalEvents: number
}) {
  if (events.isError && stream.length === 0) {
    return (
      <div className="px-6">
        <ResultsError
          error={events.error}
          onRetry={() => {
            void events.refetch()
          }}
        />
      </div>
    )
  }
  if (events.isPending) {
    return (
      <div aria-busy="true">
        <EventListHeader showUser={false} />
        <p className="px-6 py-4 text-text-muted">Loading activity…</p>
      </div>
    )
  }
  if (stream.length === 0) {
    return (
      <p className="px-6 py-4 text-text-muted">
        No events in this project yet.
      </p>
    )
  }
  return (
    <EventList
      events={stream}
      fresh={NO_FRESH}
      showUser={false}
      footer={
        <div className="flex items-center justify-between gap-4 px-6 py-3 text-xs text-text-muted">
          <span>
            {formatNumber(stream.length)} of {formatNumber(totalEvents)} events
            shown
          </span>
          {events.hasNextPage ? (
            <Button
              variant="outline"
              size="sm"
              disabled={events.isFetchingNextPage}
              onClick={() => {
                void events.fetchNextPage()
              }}
            >
              {loadMoreLabel(
                {
                  loading: events.isFetchingNextPage,
                  failed: events.isFetchNextPageError,
                },
                "Load older events",
              )}
            </Button>
          ) : (
            <span>Start of activity</span>
          )}
        </div>
      }
    />
  )
}

export function PersonScreen({
  projectId,
  personId,
}: {
  projectId: string
  personId: string
}) {
  const person = useQuery({
    queryKey: ["person", projectId, personId],
    queryFn: ({ signal }) => fetchPerson(projectId, personId, { signal }),
  })
  const events = useInfiniteQuery({
    queryKey: ["person-events", projectId, personId],
    queryFn: ({ pageParam, signal }) =>
      fetchPersonEvents(projectId, personId, { before: pageParam, signal }),
    initialPageParam: null as string | null,
    getNextPageParam: (page) => page.next_cursor,
    enabled: person.isSuccess,
  })
  const stream = useMemo(() => {
    const seen = new Set<string>()
    return (events.data?.pages ?? [])
      .flatMap((page) => page.events)
      .filter(
        ({ event_id }) => !seen.has(event_id) && Boolean(seen.add(event_id)),
      )
  }, [events.data])

  const back = (
    <Link
      to="/users"
      className="inline-flex items-center gap-1 text-xs text-text-muted underline-offset-[3px] hover:text-text hover:underline"
    >
      <ArrowLeftIcon aria-hidden="true" className="size-3" />
      All users
    </Link>
  )

  if (person.isError) {
    const missing = isApiErrorStatus(person.error, 404)
    return (
      <div className="px-6 pt-6">
        {back}
        <h1 className="mt-2">{missing ? "User not found" : "User"}</h1>
        <div className="mt-4 max-w-2xl">
          {missing ? (
            <p className="text-text-muted">
              This person isn&apos;t in the selected project. They may belong to
              another project, or the link may be incomplete.
            </p>
          ) : (
            <ResultsError
              error={person.error}
              onRetry={() => {
                void person.refetch()
              }}
            />
          )}
        </div>
      </div>
    )
  }

  if (!person.data) {
    return (
      <div className="px-6 pt-6" aria-busy="true">
        {back}
        <h1 className="mt-2">User</h1>
        <p className="mt-4 text-text-muted">Loading profile…</p>
      </div>
    )
  }

  const profile = person.data
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="flex flex-wrap items-end justify-between gap-4 px-6 pt-6 pb-4">
        <div>
          {back}
          <h1 className="mt-2 font-mono">{personName(profile)}</h1>
          <p className="mt-1 text-text-muted">
            {formatNumber(profile.event_count)} events · active{" "}
            {formatDateTime(profile.first_seen)} to{" "}
            {formatDateTime(profile.last_seen)}
          </p>
        </div>
        <Button asChild variant="outline" size="sm">
          <Link
            to="/replays"
            search={{ person: profile.person_id, range: "3m" }}
          >
            <PlayIcon aria-hidden="true" />
            Watch replays
          </Link>
        </Button>
      </header>
      <div className="flex min-h-0 flex-1 flex-col border-t border-rule-strong lg:grid lg:grid-cols-[20rem_minmax(0,1fr)]">
        <aside
          aria-label="Profile"
          className="border-rule px-6 py-4 max-lg:border-b lg:overflow-y-auto lg:border-r"
        >
          <Profile person={profile} />
        </aside>
        <section
          aria-labelledby="activity-title"
          className="flex min-h-0 min-w-0 flex-1 flex-col max-lg:min-h-[32rem]"
        >
          <h2 id="activity-title" className="caps px-6 pt-4 pb-2 text-text">
            Activity, newest first
          </h2>
          <Activity
            events={events}
            stream={stream}
            totalEvents={profile.event_count}
          />
        </section>
      </div>
    </div>
  )
}
