import { expectNoAxeViolations } from "@/test/a11y"
import { installApi, me, requests } from "@/test/api"
import { funnelResult } from "@/test/fixtures"
import { renderDashboard } from "@/test/render"
import { screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { splitWindow } from "./funnels-screen"
import { moveItem } from "./steps-editor"

const steps = [
  { event: "Cart Viewed" },
  { event: "Checkout Started" },
  { event: "Order Created" },
]
const url = (extra = "") =>
  `/funnels?project=p1&from=2026-11-01&to=2026-11-07&steps=${encodeURIComponent(JSON.stringify(steps))}${extra}`

beforeEach(() => {
  vi.spyOn(window, "scrollTo").mockImplementation(() => undefined)
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe("Funnels screen", () => {
  it("shows each step with people, conversion, drop-off and median time", async () => {
    const fetch = installApi({
      "GET /me": me,
      "POST /projects/p1/funnels": funnelResult,
    })
    renderDashboard(url())

    const table = await screen.findByRole("table", {
      name: "People at each funnel step, with conversion and drop-off",
    })
    const rows = within(table).getAllByRole("row").slice(1)
    expect(rows.map((row) => row.textContent)).toEqual([
      "01Cart Viewed1,000100.0%–––",
      "02Checkout Started40040.0%40.0%60060.0%2 min",
      "03Order Created25025.0%62.5%15037.5%2.0 h",
    ])
    expect(
      screen.getByText(/converted from first to last step/).parentElement,
    ).toHaveTextContent("25.0%converted from first to last step")

    const body = requests(fetch).at(-1)?.body
    expect(body).toEqual({
      date_from: "2026-11-01",
      date_to: "2026-11-07",
      steps: steps.map(({ event }) => ({ event, filters: [] })),
      window_seconds: 86_400,
      breakdown: null,
      filters: [],
    })
  })

  it("shows a breakdown table when a property is chosen", async () => {
    installApi({ "GET /me": me, "POST /projects/p1/funnels": funnelResult })
    renderDashboard(
      url(
        `&breakdown=${encodeURIComponent(JSON.stringify({ kind: "context", key: "os_name" }))}`,
      ),
    )
    const table = await screen.findByRole("table", {
      name: "Funnel conversion for each value of OS",
    })
    const rows = within(table).getAllByRole("row").slice(1)
    expect(rows.map((row) => row.textContent)).toEqual([
      "Android60030050.0%21035.0%35.0%",
      "Other values40010025.0%4010.0%10.0%",
    ])
  })

  it("labels missing values and real values that look like placeholders", async () => {
    const [android, other] = funnelResult.breakdowns ?? []
    if (!android || !other) throw new Error("fixture changed")
    installApi({
      "GET /me": me,
      "POST /projects/p1/funnels": {
        ...funnelResult,
        breakdowns: [
          android,
          { ...android, value: "$other" },
          { ...android, value: "$none" },
          { ...android, value: null },
          other,
        ],
      },
    })
    renderDashboard(
      url(
        `&breakdown=${encodeURIComponent(JSON.stringify({ kind: "property", key: "plan" }))}`,
      ),
    )
    const table = await screen.findByRole("table", {
      name: "Funnel conversion for each value of plan",
    })
    const labels = within(table)
      .getAllByRole("rowheader")
      .map((cell) => cell.textContent)
    expect(labels).toEqual([
      "Android",
      "$other",
      "$none",
      "(not set)",
      "Other values",
    ])
  })

  it("reorders steps with buttons and Alt+arrows, announcing the move", async () => {
    installApi({ "GET /me": me, "POST /projects/p1/funnels": funnelResult })
    const user = userEvent.setup()
    const { router } = renderDashboard(url())
    await screen.findByRole("table", { name: /People at each funnel step/ })

    await user.click(screen.getByRole("button", { name: "Move step 3 up" }))
    await waitFor(() => {
      expect(router.state.location.search).toMatchObject({
        steps: [
          { event: "Cart Viewed" },
          { event: "Order Created" },
          { event: "Checkout Started" },
        ],
      })
    })
    expect(screen.getByRole("status", { name: "" })).toBeDefined()
    expect(
      screen.getByText("Moved Order Created to step 2 of 3"),
    ).toBeInTheDocument()
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Move step 2 up" }),
      ).toHaveFocus()
    })

    await user.keyboard("{Alt>}{ArrowUp}{/Alt}")
    await waitFor(() => {
      expect(router.state.location.search).toMatchObject({
        steps: [
          { event: "Order Created" },
          { event: "Cart Viewed" },
          { event: "Checkout Started" },
        ],
      })
    })
    expect(
      screen.getByRole("button", { name: "Move step 1 up" }),
    ).toBeDisabled()

    await user.click(screen.getByRole("button", { name: "Remove step 3" }))
    await waitFor(() => {
      expect(router.state.location.search).toMatchObject({
        steps: [{ event: "Order Created" }, { event: "Cart Viewed" }],
      })
    })
  })

  it("edits the conversion window", async () => {
    installApi({ "GET /me": me, "POST /projects/p1/funnels": funnelResult })
    const user = userEvent.setup()
    const { router } = renderDashboard(url())
    await screen.findByRole("table", { name: /People at each funnel step/ })

    const amount = screen.getByRole("textbox", {
      name: "Conversion window length",
    })
    expect(amount).toHaveValue("1")
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Conversion window unit" }),
      "hours",
    )
    await user.clear(amount)
    await user.type(amount, "6")
    await waitFor(() => {
      expect(router.state.location.search).toMatchObject({ window: 21_600 })
    })
    await user.clear(amount)
    await user.type(amount, "0")
    expect(
      screen.getByText("Use a whole number between 1 minute and 90 days."),
    ).toBeInTheDocument()
    expect(amount).toHaveAttribute("aria-invalid", "true")
  })

  it("asks for two steps before querying", async () => {
    const fetch = installApi({ "GET /me": me })
    renderDashboard("/funnels?project=p1")
    expect(
      await screen.findByRole("heading", {
        name: "Add two steps to see the funnel",
      }),
    ).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled()
    expect(
      requests(fetch).some(({ url }) => url.pathname.includes("/funnels")),
    ).toBe(false)
  })

  it("has no detectable accessibility problems", async () => {
    installApi({ "GET /me": me, "POST /projects/p1/funnels": funnelResult })
    renderDashboard(
      url(
        `&breakdown=${encodeURIComponent(JSON.stringify({ kind: "context", key: "os_name" }))}`,
      ),
    )
    await screen.findByRole("table", { name: /for each value/ })
    await expectNoAxeViolations()
  })
})

describe("funnel helpers", () => {
  it("moves items without mutating", () => {
    const items = ["a", "b", "c"]
    expect(moveItem(items, 2, 0)).toEqual(["c", "a", "b"])
    expect(moveItem(items, 0, 5)).toEqual(items)
    expect(items).toEqual(["a", "b", "c"])
  })

  it("splits a window into the largest exact unit", () => {
    expect(splitWindow(86_400 * 7)).toEqual({ amount: 7, unit: 86_400 })
    expect(splitWindow(5_400)).toEqual({ amount: 90, unit: 60 })
    expect(splitWindow(7_200)).toEqual({ amount: 2, unit: 3_600 })
  })
})
