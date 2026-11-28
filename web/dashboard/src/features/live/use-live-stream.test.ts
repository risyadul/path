import { installApi, makeEvent, urlOf } from "@/test/api"
import { act, renderHook } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { POLL_INTERVAL_MS, retryDelay, useLiveStream } from "./use-live-stream"

const LIVE = "GET /projects/:project/events/live"

function setVisibility(state: DocumentVisibilityState) {
  Object.defineProperty(document, "visibilityState", {
    configurable: true,
    get: () => state,
  })
  document.dispatchEvent(new Event("visibilitychange"))
}

const afterParams = (fetch: ReturnType<typeof installApi>) =>
  fetch.mock.calls.map(([url]) => urlOf(url).searchParams.get("after"))

beforeEach(() => {
  vi.useFakeTimers()
})

afterEach(() => {
  setVisibility("visible")
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe("useLiveStream", () => {
  it("polls every two seconds after the cursor and merges without duplicates", async () => {
    const a = makeEvent()
    const b = makeEvent()
    const c = makeEvent()
    const pages = [
      { events: [b, a], next_cursor: "c1" },
      { events: [c, b], next_cursor: "c2" },
      { events: [], next_cursor: null },
    ]
    const fetch = installApi({ [LIVE]: () => pages.shift() ?? pages[0] })

    const { result } = renderHook(() => useLiveStream("p1", { paused: false }))
    await act(() => vi.advanceTimersByTimeAsync(0))
    expect(result.current.events.map((e) => e.event_id)).toEqual([
      b.event_id,
      a.event_id,
    ])
    expect(result.current.hasLoaded).toBe(true)
    expect(result.current.fresh.size).toBe(0)

    await act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS))
    expect(result.current.events.map((e) => e.event_id)).toEqual([
      c.event_id,
      b.event_id,
      a.event_id,
    ])
    expect([...result.current.fresh]).toEqual([c.event_id])

    await act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS))
    // A null cursor keeps the last one.
    await act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS))
    expect(afterParams(fetch)).toEqual([null, "c1", "c2", "c2"])
  })

  it("stops polling while paused and catches up straight away on resume", async () => {
    const fetch = installApi({
      [LIVE]: { events: [makeEvent()], next_cursor: "c1" },
    })
    const { result, rerender } = renderHook(
      ({ paused }) => useLiveStream("p1", { paused }),
      { initialProps: { paused: false } },
    )
    await act(() => vi.advanceTimersByTimeAsync(0))
    expect(fetch).toHaveBeenCalledTimes(1)

    rerender({ paused: true })
    await act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS * 5))
    expect(fetch).toHaveBeenCalledTimes(1)
    expect(result.current.polling).toBe(false)

    rerender({ paused: false })
    await act(() => vi.advanceTimersByTimeAsync(0))
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(afterParams(fetch)).toEqual([null, "c1"])
  })

  it("stops polling while the tab is hidden", async () => {
    const fetch = installApi({ [LIVE]: { events: [], next_cursor: null } })
    renderHook(() => useLiveStream("p1", { paused: false }))
    await act(() => vi.advanceTimersByTimeAsync(0))

    act(() => {
      setVisibility("hidden")
    })
    await act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS * 3))
    expect(fetch).toHaveBeenCalledTimes(1)

    act(() => {
      setVisibility("visible")
    })
    await act(() => vi.advanceTimersByTimeAsync(0))
    expect(fetch).toHaveBeenCalledTimes(2)
  })

  it("fetches again immediately when a page is full", async () => {
    const full = Array.from({ length: 100 }, () => makeEvent())
    const pages = [
      { events: full, next_cursor: "c1" },
      { events: [], next_cursor: null },
    ]
    const fetch = installApi({ [LIVE]: () => pages.shift() ?? pages[0] })
    renderHook(() => useLiveStream("p1", { paused: false }))

    await act(() => vi.advanceTimersByTimeAsync(0))
    await act(() => vi.advanceTimersByTimeAsync(0))
    expect(afterParams(fetch)).toEqual([null, "c1"])
  })

  it("keeps the events, reports the error and backs off while the API is down", async () => {
    const event = makeEvent()
    let down = false
    const fetch = installApi({
      [LIVE]: () => {
        if (down) throw new TypeError("Failed to fetch")
        return { events: [event], next_cursor: "c1" }
      },
    })
    const { result } = renderHook(() => useLiveStream("p1", { paused: false }))
    await act(() => vi.advanceTimersByTimeAsync(0))

    down = true
    await act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS))
    expect(result.current.error).toBeTruthy()
    expect(result.current.events).toHaveLength(1)
    expect(fetch).toHaveBeenCalledTimes(2)

    // Second attempt waits 2 s, the third 4 s.
    await act(() => vi.advanceTimersByTimeAsync(retryDelay(1)))
    expect(fetch).toHaveBeenCalledTimes(3)
    await act(() => vi.advanceTimersByTimeAsync(retryDelay(2) - 1))
    expect(fetch).toHaveBeenCalledTimes(3)

    down = false
    act(() => {
      result.current.retryNow()
    })
    await act(() => vi.advanceTimersByTimeAsync(0))
    expect(result.current.error).toBeNull()
  })

  it("merges ascending, overlapping pages after the cursor and keeps newest first", async () => {
    const a = makeEvent()
    const b = makeEvent()
    const c = makeEvent()
    const d = makeEvent()
    const e = makeEvent()
    const pages = [
      // First load: newest first, no cursor.
      { events: [b, a], next_cursor: "cb" },
      // `after` pages are oldest first and repeat the 5 s overlap.
      { events: [a, b, c, d], next_cursor: "cd" },
      { events: [c, d, e], next_cursor: "ce" },
      { events: [e], next_cursor: "ce" },
    ]
    const fetch = installApi({ [LIVE]: () => pages.shift() ?? pages[0] })
    const { result } = renderHook(() => useLiveStream("p1", { paused: false }))

    await act(() => vi.advanceTimersByTimeAsync(0))
    await act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS))
    expect(result.current.events.map((x) => x.event_id)).toEqual(
      [d, c, b, a].map((x) => x.event_id),
    )
    expect([...result.current.fresh]).toEqual([c.event_id, d.event_id])

    await act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS))
    await act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS))
    expect(result.current.events.map((x) => x.event_id)).toEqual(
      [e, d, c, b, a].map((x) => x.event_id),
    )
    expect(result.current.fresh.size).toBe(0)
    expect(afterParams(fetch)).toEqual([null, "cb", "cd", "ce"])
  })

  it("does not follow a full page of repeats back into the overlap window", async () => {
    const burst = Array.from({ length: 100 }, () => makeEvent())
    const pages = [
      { events: [...burst].reverse(), next_cursor: "newest" },
      // More than a page arrived inside the overlap: all repeats, older cursor.
      { events: burst, next_cursor: "inside-overlap" },
      { events: [], next_cursor: "newest" },
    ]
    const fetch = installApi({ [LIVE]: () => pages.shift() ?? pages[0] })
    renderHook(() => useLiveStream("p1", { paused: false }))

    // A full first page is followed straight away…
    await act(() => vi.advanceTimersByTimeAsync(0))
    await act(() => vi.advanceTimersByTimeAsync(0))
    expect(afterParams(fetch)).toEqual([null, "newest"])
    // …but a full page with nothing new waits and keeps the cursor.
    await act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS - 1))
    expect(fetch).toHaveBeenCalledTimes(2)
    await act(() => vi.advanceTimersByTimeAsync(1))
    expect(afterParams(fetch)).toEqual([null, "newest", "newest"])
  })

  it("caps the retry delay", () => {
    expect(retryDelay(1)).toBe(2_000)
    expect(retryDelay(3)).toBe(8_000)
    expect(retryDelay(20)).toBe(30_000)
  })
})
