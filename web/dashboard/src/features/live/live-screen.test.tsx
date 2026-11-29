import { expectNoAxeViolations } from "@/test/a11y"
import { apiError, installApi, installLayout, makeEvent, me } from "@/test/api"
import { renderDashboard, searchOf } from "@/test/render"
import type { PathEvent } from "@/lib/api/schemas"
import { act, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { POLL_INTERVAL_MS } from "./use-live-stream"
import { decodeLivePage } from "@/lib/api/schemas"
import {
  serverLivePage,
  serverNetworkEventWithoutStatus,
} from "@/test/server-responses"

const LIVE = "GET /projects/:project/events/live"

const order = makeEvent({ event: "Order Placed", type: "track" })
const home = makeEvent({
  event: "Home",
  type: "screen",
  properties: {},
  user_id: null,
  screen: { name: "Home", seq: 0, previous: null },
})
const tap = makeEvent({
  event: "Tapped “Pay now”",
  type: "autocapture",
  properties: {},
  element: {
    selector: "[root]>MaterialButton:eq(0)#btnPay",
    path_id: "checkout.pay",
    interaction: "tap",
    target: { class: "MaterialButton", res_id: "btnPay", text: "Pay now" },
    x_dp: 40,
    y_dp: 12,
  },
})
const failure = makeEvent({
  event: "Request Failed",
  type: "network_error",
  properties: {},
  network: {
    method: "POST",
    path: "/v2/payments",
    status: 503,
    duration_ms: 1840,
  },
})
const initial = [failure, tap, home, order]

let restoreLayout: () => void

beforeEach(() => {
  vi.spyOn(window, "scrollTo").mockImplementation(() => undefined)
  restoreLayout = installLayout()
})

afterEach(() => {
  restoreLayout()
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

function serve(pages: { events: PathEvent[]; next_cursor: string | null }[]) {
  const last = pages.at(-1)
  return installApi({
    "GET /me": me,
    [LIVE]: () => pages.shift() ?? last,
  })
}

const rowFor = (name: string) =>
  screen.getByRole("button", { name: new RegExp(name), expanded: false })

describe("Live events screen", () => {
  it("lists events newest first with their type", async () => {
    serve([{ events: initial, next_cursor: "c1" }])
    renderDashboard("/live?project=p1")

    const list = await screen.findByRole("list", {
      name: "Events, newest first",
    })
    const rows = within(list).getAllByRole("button")
    expect(rows.map((row) => row.textContent)).toEqual([
      expect.stringContaining("Request Failed"),
      expect.stringContaining("Tapped “Pay now”"),
      expect.stringContaining("Home"),
      expect.stringContaining("Order Placed"),
    ])
    expect(rows[0]).toHaveTextContent("Network error")
    expect(rows[1]).toHaveTextContent("Tap")
    expect(screen.getByText("4 events")).toBeInTheDocument()
  })

  it("shows events whose context values are null as dashes", async () => {
    const { events } = decodeLivePage({
      ...serverLivePage,
      events: [serverNetworkEventWithoutStatus, ...serverLivePage.events],
    })
    serve([{ events, next_cursor: "c1" }])
    const user = userEvent.setup()
    renderDashboard("/live?project=p1")

    const list = await screen.findByRole("list", {
      name: "Events, newest first",
    })
    const rows = within(list).getAllByRole("button")
    expect(rows).toHaveLength(3)
    const [empty] = rows.filter((row) => row.textContent.includes("$network"))
    const full = rows.find((row) => row.textContent.includes("$autocapture"))
    expect(empty).not.toHaveTextContent("null")
    expect(empty).toHaveTextContent("—")
    expect(full).toHaveTextContent("5.2.0 · Android 15")

    await user.click(empty as HTMLElement)
    const [detail] = await screen.findAllByRole("region", {
      name: "$network details",
    })
    const deviceSection = within(detail as HTMLElement)
      .getByRole("heading", { name: "Device & app" })
      .closest("section")
    expect(deviceSection).not.toHaveTextContent("null")
    expect(
      within(detail as HTMLElement).getByText("app").nextElementSibling,
    ).toHaveTextContent("—")
    expect(
      within(detail as HTMLElement).getByText("status").nextElementSibling,
    ).toHaveTextContent("—")
    expect(
      within(detail as HTMLElement).getByText("duration").nextElementSibling,
    ).toHaveTextContent("—")
  })

  it("filters by type and name and keeps the filters in the URL", async () => {
    serve([{ events: initial, next_cursor: "c1" }])
    const user = userEvent.setup()
    const { router } = renderDashboard("/live?project=p1")
    await screen.findByRole("list", { name: "Events, newest first" })

    const trackChip = screen.getByRole("button", { name: /^Track/ })
    expect(trackChip).toHaveAccessibleName("Track, 1 event")
    await user.click(trackChip)
    await user.click(screen.getByRole("button", { name: /^Tap/ }))
    expect(trackChip).toHaveAttribute("aria-pressed", "true")
    await waitFor(() => {
      expect(searchOf(router)).toEqual({
        project: "p1",
        type: "track,autocapture",
      })
    })
    expect(screen.getByText("2 of 4 events match")).toBeInTheDocument()

    await user.type(
      screen.getByRole("searchbox", { name: "Search event names" }),
      "pay",
    )
    await waitFor(() => {
      expect(searchOf(router)).toEqual({
        project: "p1",
        type: "track,autocapture",
        q: "pay",
      })
    })
    const list = screen.getByRole("list", { name: "Events, newest first" })
    expect(within(list).getAllByRole("button")).toHaveLength(1)
    expect(within(list).getByRole("button")).toHaveTextContent("Pay now")

    await user.click(screen.getByRole("button", { name: "Clear filters" }))
    await waitFor(() => {
      expect(searchOf(router)).toEqual({ project: "p1" })
    })
    expect(screen.getByRole("searchbox")).toHaveValue("")
  })

  it("restores filters from a shared link", async () => {
    serve([{ events: initial, next_cursor: "c1" }])
    renderDashboard("/live?project=p1&type=network_error&q=request")

    await screen.findByText("1 of 4 events match")
    expect(screen.getByRole("searchbox")).toHaveValue("request")
    expect(
      screen.getByRole("button", { name: /^Network error/ }),
    ).toHaveAttribute("aria-pressed", "true")
  })

  it("says so when nothing matches", async () => {
    serve([{ events: initial, next_cursor: "c1" }])
    renderDashboard("/live?project=p1&q=nothing-like-this")

    expect(await screen.findByText("No events match.")).toBeInTheDocument()
  })

  it("expands a row to show properties, device and the tapped element", async () => {
    serve([{ events: initial, next_cursor: "c1" }])
    const user = userEvent.setup()
    renderDashboard("/live?project=p1")
    await screen.findByRole("list", { name: "Events, newest first" })

    const row = rowFor("Pay now")
    await user.click(row)
    expect(row).toHaveAttribute("aria-expanded", "true")
    const detail = screen.getByRole("region", {
      name: "Tapped “Pay now” details",
    })
    expect(within(detail).getByText("Tapped element")).toBeInTheDocument()
    expect(within(detail).getByText("btnPay")).toBeInTheDocument()
    expect(within(detail).getByText("Google Pixel 9")).toBeInTheDocument()
    expect(
      within(detail).getByRole("link", { name: "Watch session" }),
    ).toHaveAttribute(
      "href",
      `/replays/${tap.session_id}?at=${String(Date.parse(tap.timestamp))}&project=p1`,
    )
    const define = within(detail).getByRole("link", {
      name: "Define from this tap",
    })
    const draft = JSON.parse(
      new URL(define.getAttribute("href") ?? "", "http://x").searchParams.get(
        "draft",
      ) ?? "null",
    ) as unknown
    expect(draft).toEqual({
      name: "Tap · Pay now · Checkout",
      rule: {
        version: 1,
        match: "all",
        conditions: [
          { field: "event", op: "eq", value: "Tapped “Pay now”" },
          { field: "screen_name", op: "eq", value: "Checkout" },
          { field: "element_path_id", op: "eq", value: "checkout.pay" },
        ],
      },
    })

    // Keyboard: Enter collapses, arrows move between rows.
    row.focus()
    await user.keyboard("{Enter}")
    expect(row).toHaveAttribute("aria-expanded", "false")
    await user.keyboard("{ArrowDown}")
    await waitFor(() => {
      expect(rowFor("Home")).toHaveFocus()
    })
  })

  it("shows the failed request for network errors", async () => {
    serve([{ events: initial, next_cursor: "c1" }])
    const user = userEvent.setup()
    renderDashboard("/live?project=p1")
    await screen.findByRole("list", { name: "Events, newest first" })

    await user.click(rowFor("Request Failed"))
    const detail = screen.getByRole("region", {
      name: "Request Failed details",
    })
    expect(within(detail).getByText("POST /v2/payments")).toBeInTheDocument()
    expect(within(detail).getByText("1.8 s")).toBeInTheDocument()
  })

  it("pauses and resumes the stream", async () => {
    serve([{ events: initial, next_cursor: "c1" }])
    const user = userEvent.setup()
    renderDashboard("/live?project=p1")
    await screen.findByRole("list", { name: "Events, newest first" })
    expect(screen.getByRole("status")).toHaveTextContent("Streaming")

    const pause = screen.getByRole("button", { name: "Pause" })
    await user.click(pause)
    expect(pause).toHaveAttribute("aria-pressed", "true")
    expect(pause).toHaveAccessibleName("Resume")
    expect(screen.getByRole("status")).toHaveTextContent("Paused")

    await user.click(pause)
    expect(screen.getByRole("status")).toHaveTextContent("Streaming")
  })

  it("shows setup help when the project has no events yet", async () => {
    serve([{ events: [], next_cursor: null }])
    renderDashboard("/live?project=p1")

    expect(
      await screen.findByRole("heading", {
        name: "No events yet — send one from the SDK",
      }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole("button", { name: "Copy start snippet" }),
    ).toBeInTheDocument()
    expect(screen.queryByRole("search")).not.toBeInTheDocument()
  })

  it("keeps the list and offers a retry when Path cannot be reached", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    let down = false
    installApi({
      "GET /me": me,
      [LIVE]: () => {
        if (down) return apiError(503, "unavailable")
        return { events: initial, next_cursor: "c1" }
      },
    })
    renderDashboard("/live?project=p1")
    await screen.findByRole("list", { name: "Events, newest first" })

    down = true
    await act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS))
    const alert = await screen.findByRole("alert")
    expect(alert).toHaveTextContent("Can't reach Path.")
    expect(screen.getByRole("status")).toHaveTextContent("Reconnecting")
    expect(
      screen.getByRole("list", { name: "Events, newest first" }),
    ).toBeInTheDocument()

    down = false
    await userEvent
      .setup({ advanceTimers: (ms) => vi.advanceTimersByTime(ms) })
      .click(within(alert).getByRole("button", { name: "Try now" }))
    await waitFor(() => {
      expect(screen.queryByRole("alert")).not.toBeInTheDocument()
    })
  })

  it("goes to sign-in when the session expires while streaming", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    let expired = false
    installApi({
      "GET /me": () => (expired ? apiError(401, "unauthorized") : me),
      [LIVE]: () =>
        expired
          ? apiError(401, "unauthorized")
          : { events: initial, next_cursor: "c1" },
    })
    const { router } = renderDashboard("/live?project=p1&type=track")
    await screen.findByRole("list", { name: "Events, newest first" })

    expired = true
    await act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS))
    expect(
      await screen.findByRole("heading", { name: "Sign in" }),
    ).toBeInTheDocument()
    expect(searchOf(router)).toEqual({
      redirect: "/live?project=p1&type=track",
    })
  })

  it("keeps the reader's place when new events arrive above", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const many = Array.from({ length: 60 }, () => makeEvent())
    const newer = [
      makeEvent({ event: "Promo Applied" }),
      makeEvent({ event: "Promo Applied" }),
    ]
    serve([
      { events: [...many].reverse(), next_cursor: "c1" },
      { events: newer, next_cursor: "c2" },
      { events: [], next_cursor: "c2" },
    ])
    renderDashboard("/live?project=p1")
    await screen.findByRole("list", { name: "Events, newest first" })

    const scroller = screen.getByTestId("event-scroller")
    act(() => {
      scroller.scrollTop = 320
      scroller.dispatchEvent(new Event("scroll"))
    })

    await act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS))
    const pill = await screen.findByRole("button", { name: "2 new events" })
    expect(scroller.scrollTop).toBe(320 + 2 * 32)

    await userEvent
      .setup({ advanceTimers: (ms) => vi.advanceTimersByTime(ms) })
      .click(pill)
    expect(scroller.scrollTop).toBe(0)
    expect(
      screen.queryByRole("button", { name: /new event/ }),
    ).not.toBeInTheDocument()
  })

  it("adds new events at the top when the reader is at the top", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const promo = makeEvent({ event: "Promo Applied" })
    serve([
      { events: initial, next_cursor: "c1" },
      { events: [promo], next_cursor: "c2" },
      { events: [], next_cursor: "c2" },
    ])
    renderDashboard("/live?project=p1")
    const list = await screen.findByRole("list", {
      name: "Events, newest first",
    })

    await act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS))
    await waitFor(() => {
      expect(within(list).getAllByRole("button")[0]).toHaveTextContent(
        "Promo Applied",
      )
    })
    expect(screen.getByTestId("event-scroller").scrollTop).toBe(0)
    expect(
      screen.queryByRole("button", { name: /new event/ }),
    ).not.toBeInTheDocument()
  })

  it("has no detectable accessibility problems", async () => {
    serve([{ events: initial, next_cursor: "c1" }])
    const user = userEvent.setup()
    renderDashboard("/live?project=p1&type=autocapture")
    await screen.findByRole("list", { name: "Events, newest first" })
    await user.click(rowFor("Pay now"))
    await expectNoAxeViolations()
  })
})
