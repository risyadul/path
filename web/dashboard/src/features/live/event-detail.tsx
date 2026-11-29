import { nameFromEvent, ruleFromEvent } from "@/features/data/rule"
import type { PathEvent } from "@/lib/api/schemas"
import { Link } from "@tanstack/react-router"
import { CopyButton } from "./copy-button"
import { formatDuration, joinReported, MISSING, shortId } from "./format"

type Entries = readonly (readonly [string, unknown])[]

function present(value: unknown) {
  return value !== null && value !== undefined && value !== ""
}

function display(value: unknown): string {
  if (typeof value === "string") return value
  if (typeof value === "number" || typeof value === "boolean") {
    return String(value)
  }
  return JSON.stringify(value)
}

function ValueList({ entries }: { entries: Entries }) {
  const shown = entries.filter(([, value]) => present(value))
  if (shown.length === 0) {
    return <p className="py-1 text-xs text-text-subtle italic">None sent</p>
  }
  return (
    <dl className="grid grid-cols-[minmax(6rem,auto)_1fr] gap-x-4 font-mono text-xs">
      {shown.map(([key, value]) => (
        <div key={key} className="contents">
          <dt className="border-b border-rule py-1 text-text-muted">{key}</dt>
          <dd className="min-w-0 border-b border-rule py-1 [overflow-wrap:anywhere]">
            {display(value)}
          </dd>
        </div>
      ))}
    </dl>
  )
}

function Section({ title, entries }: { title: string; entries: Entries }) {
  return (
    <section className="min-w-0">
      <h2 className="caps mb-1 border-b border-rule-strong pb-1">{title}</h2>
      <ValueList entries={entries} />
    </section>
  )
}

function Identifier({
  label,
  value,
  copyLabel,
}: {
  label: string
  value: string
  copyLabel: string
}) {
  return (
    <span className="inline-flex items-center gap-2">
      <span className="caps">{label}</span>
      <span className="font-mono text-xs" title={value}>
        {shortId(value)}
      </span>
      <CopyButton value={value} label={copyLabel} />
    </span>
  )
}

function SubjectSection({ event }: { event: PathEvent }) {
  if (event.element) {
    const { element } = event
    const position =
      element.x_dp != null && element.y_dp != null
        ? `${String(element.x_dp)}, ${String(element.y_dp)} dp`
        : null
    return (
      <Section
        title="Tapped element"
        entries={[
          ["text", element.target.text],
          ["resource id", element.target.res_id],
          ["class", element.target.class],
          ["stable id", element.path_id],
          ["gesture", element.interaction],
          ["position", position],
          ["selector", element.selector],
        ]}
      />
    )
  }
  if (event.network) {
    const { network } = event
    return (
      <Section
        title="Failed request"
        entries={[
          ["request", `${network.method} ${network.path}`],
          ["status", network.status ?? MISSING],
          [
            "duration",
            network.duration_ms == null
              ? MISSING
              : formatDuration(network.duration_ms),
          ],
        ]}
      />
    )
  }
  return (
    <Section
      title="Screen"
      entries={[
        ["name", event.screen.name],
        ["came from", event.screen.previous],
        [
          "screen in session",
          event.screen.seq == null
            ? MISSING
            : `#${String(event.screen.seq + 1)}`,
        ],
      ]}
    />
  )
}

export function EventDetail({ event }: { event: PathEvent }) {
  const { context } = event
  const delay = Date.parse(event.received_at) - Date.parse(event.timestamp)

  return (
    <div className="border-t border-rule bg-surface-sunken py-4 pr-6 pl-4 lg:pl-[calc(1rem+1.75rem+0.75rem)]">
      <div className="mb-4 flex flex-wrap items-center gap-x-6 gap-y-2">
        <span className="inline-flex items-center gap-2">
          <span className="caps">User</span>
          <span className="font-mono text-xs">
            {event.user_id ?? "Anonymous"}
          </span>
        </span>
        <Identifier
          label="Device ID"
          value={event.anonymous_id}
          copyLabel="Copy device ID"
        />
        <Identifier
          label="Session"
          value={event.session_id}
          copyLabel="Copy session ID"
        />
        {Number.isFinite(delay) && delay >= 0 ? (
          <span className="inline-flex items-center gap-2">
            <span className="caps">Arrived</span>
            <span className="font-mono text-xs">
              {formatDuration(delay)} after it happened
            </span>
          </span>
        ) : null}
        <span className="ml-auto flex flex-wrap gap-4 font-medium">
          {event.type === "autocapture" && event.element ? (
            <Link
              to="/data"
              search={{
                draft: {
                  name: nameFromEvent(event),
                  rule: ruleFromEvent(event),
                },
              }}
              className="underline decoration-rule-strong underline-offset-[3px] hover:decoration-current"
            >
              Define from this tap
            </Link>
          ) : null}
          <Link
            to="/users/$userId"
            params={{ userId: event.person_id }}
            className="underline decoration-rule-strong underline-offset-[3px] hover:decoration-current"
          >
            View user
          </Link>
          <Link
            to="/replays/$sessionId"
            params={{ sessionId: event.session_id }}
            // The player opens at this event's moment.
            search={{ at: Date.parse(event.timestamp) || undefined }}
            className="underline decoration-rule-strong underline-offset-[3px] hover:decoration-current"
          >
            Watch session
          </Link>
        </span>
      </div>
      <div className="grid gap-x-8 gap-y-4 lg:grid-cols-3">
        <Section
          title="Properties"
          entries={Object.entries(event.properties)}
        />
        <Section
          title="Device & app"
          entries={[
            [
              "app",
              joinReported([
                context.app.version,
                context.app.build == null ? null : `(${context.app.build})`,
              ]),
            ],
            ["os", joinReported([context.os.name, context.os.version])],
            [
              "device",
              joinReported([context.device.manufacturer, context.device.model]),
            ],
            [
              "network",
              joinReported(
                [context.network.type, context.network.carrier],
                " · ",
              ),
            ],
            ["locale", context.locale ?? MISSING],
            ["sdk", joinReported([context.sdk.name, context.sdk.version])],
          ]}
        />
        <SubjectSection event={event} />
      </div>
      <details className="group mt-4">
        <summary className="caps w-fit cursor-pointer rounded-xs hover:text-text">
          Raw event
        </summary>
        <pre className="mt-2 max-h-64 overflow-auto rounded-sm border border-rule bg-surface p-3 font-mono text-xs">
          {JSON.stringify(event, null, 2)}
        </pre>
      </details>
    </div>
  )
}
