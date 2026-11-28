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

  it("caps the retry delay", () => {
    expect(retryDelay(1)).toBe(2_000)
    expect(retryDelay(3)).toBe(8_000)
    expect(retryDelay(20)).toBe(30_000)
  })
})
