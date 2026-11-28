import { makeEvent } from "@/test/api"
import { describe, expect, it } from "vitest"
import { LIVE_EVENT_CAP, mergeEvents } from "./merge-events"

const ids = (events: readonly { event_id: string }[]) =>
  events.map(({ event_id }) => event_id)

describe("mergeEvents", () => {
  it("puts new events on top, newest first by arrival", () => {
    const a = makeEvent()
    const b = makeEvent()
    const c = makeEvent()
    const d = makeEvent()

    const first = mergeEvents([], [b, a])
    expect(ids(first.events)).toEqual([b.event_id, a.event_id])

    // Pages can arrive in any order; the list stays sorted.
    const second = mergeEvents(first.events, [c, d])
    expect(ids(second.events)).toEqual([
      d.event_id,
      c.event_id,
      b.event_id,
      a.event_id,
    ])
    expect([...second.added]).toEqual([c.event_id, d.event_id])
  })

  it("drops events it already has, keeping the existing objects", () => {
    const a = makeEvent()
    const b = makeEvent()
    const first = mergeEvents([], [b, a])

    const repeat = mergeEvents(first.events, [{ ...b }, { ...a }, { ...b }])
    expect(repeat.events).toBe(first.events)
    expect(repeat.added.size).toBe(0)

    const c = makeEvent()
    const next = mergeEvents(first.events, [c, { ...b }, c])
    expect(ids(next.events)).toEqual([c.event_id, b.event_id, a.event_id])
    expect(next.events[1]).toBe(b)
  })

  it("keeps newest first when a page arrives oldest first with overlap", () => {
    const [a, b, c] = [makeEvent(), makeEvent(), makeEvent()]
    const first = mergeEvents([], [b, a])
    const next = mergeEvents(first.events, [a, b, c])
    expect(ids(next.events)).toEqual([c.event_id, b.event_id, a.event_id])
    expect([...next.added]).toEqual([c.event_id])
  })

  it("keeps at most the newest 1,000 events", () => {
    const many = Array.from({ length: LIVE_EVENT_CAP + 5 }, () => makeEvent())
    const { events } = mergeEvents([], many)
    expect(events).toHaveLength(LIVE_EVENT_CAP)
    expect(events[0]).toBe(many.at(-1))

    const stale = makeEvent({ received_at: "2026-01-01T00:00:00Z" })
    const result = mergeEvents(events, [stale])
    expect(result.events).toHaveLength(LIVE_EVENT_CAP)
    expect(result.added.has(stale.event_id)).toBe(false)
  })
})
