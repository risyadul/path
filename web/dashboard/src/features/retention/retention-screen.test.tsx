import { expectNoAxeViolations } from "@/test/a11y"
import { defined, installApi, me, requests } from "@/test/api"
import { retentionResult } from "@/test/fixtures"
import { renderDashboard } from "@/test/render"
import { screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { averageRow, heatLevel } from "./cohort-table"

const url =
  "/retention?project=p1&from=2026-11-01&to=2026-11-03&start=Signed%20Up&return=Order%20Created"

beforeEach(() => {
  vi.spyOn(window, "scrollTo").mockImplementation(() => undefined)
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe("Retention screen", () => {
  it("draws the cohort triangle with percentages, counts and shading", async () => {
    const fetch = installApi({
      "GET /me": me,
      "POST /projects/p1/retention": retentionResult,
    })
    renderDashboard(url)

    const table = await screen.findByRole("table", {
      name: /Share of each cohort/,
    })
    const rows = within(table).getAllByRole("row")
    expect(rows[0]).toHaveTextContent("CohortPeopleDay 0Day 1Day 2")
    expect(rows.slice(1).map((row) => row.textContent)).toEqual([
      // Weighted by the cohorts that reached each day: 100/300 and 50/200.
      "All cohorts350100.0%≈35033.3%≈11725.0%≈88",
      "Nov 1, 2026200100.0%20040.0%8025.0%50",
      "Nov 2, 2026100100.0%10020.0%20Day 2: not reached yet",
      "Nov 3, 202650100.0%50Day 1: not reached yetDay 2: not reached yet",
    ])
    const cell = within(defined(rows[2])).getByText("40.0%").closest("td")
    expect(cell?.getAttribute("style")).toBe(
      "background: var(--heat-4); color: var(--heat-4-text);",
    )

    expect(requests(fetch).at(-1)?.body).toEqual({
      date_from: "2026-11-01",
      date_to: "2026-11-03",
      start_event: "Signed Up",
      return_event: "Order Created",
      period: "day",
      periods: 8,
      filters: [],
    })
  })

  it("turns shading off and switches to weekly buckets", async () => {
    installApi({
      "GET /me": me,
      "POST /projects/p1/retention": retentionResult,
    })
    const user = userEvent.setup()
    const { router } = renderDashboard(url)
    const table = await screen.findByRole("table", {
      name: /Share of each cohort/,
    })

    await user.click(screen.getByRole("button", { name: "Shading" }))
    expect(
      within(table).getByText("40.0%").closest("td")?.getAttribute("style"),
    ).not.toContain("--heat")

    await user.click(screen.getByRole("radio", { name: "Week" }))
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Number of periods" }),
      "13",
    )
    await waitFor(() => {
      expect(router.state.location.search).toMatchObject({
        period: "week",
        periods: 13,
      })
    })
  })

  it("explains what to pick first", async () => {
    installApi({ "GET /me": me })
    renderDashboard("/retention?project=p1&start=Signed%20Up")
    expect(
      await screen.findByRole("heading", {
        name: "Choose a start and a return event",
      }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole("button", { name: "Use the start event" }),
    ).toBeInTheDocument()
  })

  it("has no detectable accessibility problems", async () => {
    installApi({
      "GET /me": me,
      "POST /projects/p1/retention": retentionResult,
    })
    renderDashboard(url)
    await screen.findByRole("table", { name: /Share of each cohort/ })
    await expectNoAxeViolations()
  })
})

describe("retention helpers", () => {
  it("maps ratios to shading steps", () => {
    expect([0, 0.01, 0.05, 0.1, 0.2, 0.4, 0.6, 0.9, 1].map(heatLevel)).toEqual([
      0, 1, 1, 2, 3, 4, 5, 6, 6,
    ])
  })

  it("averages only the cohorts that reached each period", () => {
    expect(
      averageRow(retentionResult.cohorts, 3).values.map(Math.round),
    ).toEqual([350, 117, 88])
  })
})
