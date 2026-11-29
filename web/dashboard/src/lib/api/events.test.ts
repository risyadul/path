import { installApi, makeEvent, urlOf } from "@/test/api"
import { afterEach, describe, expect, it, vi } from "vitest"
import { fetchEvent, fetchLiveEvents } from "./events"
import { decodeLivePage, livePageSchema, meSchema } from "./schemas"
import {
  serverLivePage,
  serverNetworkEventWithoutStatus,
} from "@/test/server-responses"

afterEach(() => {
  vi.unstubAllGlobals()
})

describe("live events API", () => {
  it("asks for the newest page first, then only events after the cursor", async () => {
    const fetch = installApi({
      "GET /projects/:project/events/live": { events: [], next_cursor: null },
    })

    await fetchLiveEvents("proj 1")
    await fetchLiveEvents("proj 1", { after: "c_42" })

    const urls = fetch.mock.calls.map(([url]) => urlOf(url))
    expect(urls[0]?.pathname).toBe("/api/v1/projects/proj%201/events/live")
    expect(Object.fromEntries(urls[0]?.searchParams ?? [])).toEqual({
      limit: "100",
    })
    expect(Object.fromEntries(urls[1]?.searchParams ?? [])).toEqual({
      limit: "100",
      after: "c_42",
    })
  })

  it("loads a single event", async () => {
    const event = makeEvent({ type: "autocapture" })
    const fetch = installApi({
      "GET /projects/:project/events/:event": { ...event, element: null },
    })

    await expect(fetchEvent("p1", event.event_id)).resolves.toMatchObject({
      event_id: event.event_id,
    })
    expect(urlOf(fetch.mock.calls[0]?.[0]).pathname).toBe(
      `/api/v1/projects/p1/events/${event.event_id}`,
    )
  })
})

describe("response schemas", () => {
  it("keeps events exactly as the server sends them, null context values included", () => {
    const page = decodeLivePage({
      ...serverLivePage,
      events: [...serverLivePage.events, serverNetworkEventWithoutStatus],
    })
    expect(page.events.map(({ event_id }) => event_id)).toEqual([
      "019bc460-d00b-7000-8000-000000000000",
      "019bc460-d00a-7000-8000-000000000000",
      "019bc460-d00c-7000-8000-000000000000",
    ])
    expect(page.events[0]?.context.network.carrier).toBeNull()
    expect(page.events[0]?.screen.seq).toBeNull()
    expect(page.events[2]?.network?.status).toBeNull()
  })

  it("tolerates fields the dashboard does not know yet", () => {
    const event = makeEvent()
    const page = livePageSchema.parse({
      events: [
        {
          ...event,
          ingest_region: "ap-southeast-3",
          context: {
            ...event.context,
            screen: { width: 393, height: 852, density: 2.75 },
            app: { ...event.context.app, id: "example.app" },
          },
          screen: { ...event.screen, orientation: "portrait" },
        },
      ],
      next_cursor: "c_1",
      has_more: false,
    })

    expect(page.events[0]?.event_id).toBe(event.event_id)
    expect(page.events[0]).toHaveProperty("ingest_region", "ap-southeast-3")
    expect(
      meSchema.parse({
        user: { id: "u", email: "a@example.com", role: "owner" },
        projects: [{ id: "p", name: "P", created_at: "2026-11-01" }],
        features: {},
      }).projects,
    ).toHaveLength(1)
  })

  it("accepts element and network as null or absent", () => {
    const rest: Partial<ReturnType<typeof makeEvent>> = makeEvent()
    delete rest.element
    delete rest.network
    expect(() =>
      livePageSchema.parse({ events: [rest], next_cursor: null }),
    ).not.toThrow()
  })

  it("skips events that break the contract instead of failing the page", () => {
    const event = makeEvent()
    const page = decodeLivePage({
      events: [
        { ...event, type: "pageview" },
        { ...event, event_id: undefined },
        event,
      ],
      next_cursor: null,
    })
    expect(page.events).toHaveLength(1)
    expect(page.events[0]?.event_id).toBe(event.event_id)
  })

  it("rejects a malformed page envelope", () => {
    expect(() =>
      decodeLivePage({ events: "nope", next_cursor: null }),
    ).toThrow()
  })
})
