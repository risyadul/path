import type { PathEvent } from "@/lib/api/schemas"

/** The Live list keeps at most this many events in memory. */
export const LIVE_EVENT_CAP = 1_000

function arrivalTime(event: PathEvent): number {
  const time = Date.parse(event.received_at)
  return Number.isNaN(time) ? 0 : time
}

function newestFirst(a: PathEvent, b: PathEvent): number {
  return (
    arrivalTime(b) - arrivalTime(a) ||
    (a.event_id < b.event_id ? 1 : a.event_id > b.event_id ? -1 : 0)
  )
}

export type MergeResult = {
  events: PathEvent[]
  /** Event IDs that were not in the list before this merge. */
  added: ReadonlySet<string>
}

/**
 * Adds a page of events to the list: drops events already shown (by
 * `event_id`), keeps the list newest first by arrival time and trims it to
 * `cap`. Returns the original array when nothing new arrived so React can
 * skip work.
 */
export function mergeEvents(
  current: readonly PathEvent[],
  incoming: readonly PathEvent[],
  cap: number = LIVE_EVENT_CAP,
): MergeResult {
  const known = new Set(current.map(({ event_id }) => event_id))
  const fresh: PathEvent[] = []
  for (const event of incoming) {
    if (known.has(event.event_id)) continue
    known.add(event.event_id)
    fresh.push(event)
  }

  if (fresh.length === 0) {
    return { events: current as PathEvent[], added: new Set() }
  }

  const events = [...fresh, ...current].sort(newestFirst).slice(0, cap)
  const kept = new Set(events.map(({ event_id }) => event_id))
  return {
    events,
    added: new Set(
      fresh.map(({ event_id }) => event_id).filter((id) => kept.has(id)),
    ),
  }
}
