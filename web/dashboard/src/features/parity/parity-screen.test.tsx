import { expectNoAxeViolations } from "@/test/a11y"
import { apiError, installApi, me, urlOf } from "@/test/api"
import { renderDashboard } from "@/test/render"
import { screen, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, describe, expect, it, vi } from "vitest"
import { sparkGeometry, sparkSummary } from "./diff-sparkline"
import { formatDiff, windowDays } from "./format"
import {
  collectingReport,
  emptyReport,
  failingReport,
  parityEvent,
  passingReport,
} from "./parity-fixtures"

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

function renderParity(report: unknown) {
  const fetch = installApi({
    "GET /me": me,
    "GET /projects/p1/parity": report as object,
  })
  renderDashboard("/settings/migration?project=p1")
  return fetch
}

describe("Migration (parity) screen", () => {
  it("shows a failing gate, the top events and one-sided names", async () => {
    const fetch = renderParity(failingReport)

    const banner = await screen.findByRole("region", { name: "Gate failing" })
    expect(
      within(banner).getByText("1 of the top 3 events", { exact: false }),
    ).toBeInTheDocument()
    expect(within(banner).getByText("14/14")).toBeInTheDocument()
    expect(within(banner).getByText("3/14")).toBeInTheDocument()
    const strip = within(banner).getByRole("list", {
      name: "Days in the window",
    })
    expect(within(strip).getAllByRole("listitem")).toHaveLength(14)
    expect(
      within(strip).getByText("Nov 25: outside tolerance"),
    ).toBeInTheDocument()

    const table = screen.getByRole("table")
    const rows = within(table).getAllByRole("row").slice(1)
    expect(rows).toHaveLength(3)
    const opened = within(rows[0] as HTMLElement)
    expect(
      opened.getByRole("rowheader", { name: "App Opened" }),
    ).toBeInTheDocument()
    expect(opened.getByText("28,000")).toBeInTheDocument()
    expect(opened.getByText("3.0%")).toHaveClass("text-danger")
    expect(opened.getByText("13/14")).toBeInTheDocument()
    expect(opened.getByText("Outside")).toBeInTheDocument()
    expect(
      opened.getByRole("img", {
        name: "Daily difference: 13 of 14 days within ±2.0%, largest difference +3.0% on Nov 25.",
      }),
    ).toBeInTheDocument()
    expect(
      within(rows[1] as HTMLElement).getByText("Within"),
    ).toBeInTheDocument()

    const mixpanelOnly = screen.getByRole("list", { name: /Only in Mixpanel/ })
    expect(within(mixpanelOnly).getByText("Order Placed")).toBeInTheDocument()
    const pathOnly = screen.getByRole("list", { name: /Only in Path/ })
    expect(within(pathOnly).getByText("order_created")).toBeInTheDocument()

    const parityCall = fetch.mock.calls
      .map(([input]) => urlOf(input))
      .find((url) => url.pathname.endsWith("/parity"))
    expect(parityCall?.searchParams.get("days")).toBe("14")
    await expectNoAxeViolations()
  })

  it("shows a passing gate", async () => {
    renderParity(passingReport)
    const banner = await screen.findByRole("region", { name: "Gate passed" })
    expect(
      within(banner).getByText(
        "Every top event stayed within ±2.0% on each of the last 14 days.",
      ),
    ).toBeInTheDocument()
    expect(
      screen.getByText("Every Mixpanel event also reached Path."),
    ).toBeInTheDocument()
    await expectNoAxeViolations()
  })

  it("never shows a stale passing gate as passed", async () => {
    renderParity({ ...passingReport, status: "stale", stale: true })
    const banner = await screen.findByRole("region", { name: "Stale" })
    expect(
      within(banner).getByText(/the gate is not met until the job runs again/),
    ).toBeInTheDocument()
    expect(screen.queryByText("Gate passed")).not.toBeInTheDocument()
    await expectNoAxeViolations()
  })

  it("explains when there are not enough days and the job looks stopped", async () => {
    renderParity(collectingReport)
    const banner = await screen.findByRole("region", {
      name: "Stale",
    })
    // Days collected and passing streak are both 5 of 14.
    expect(within(banner).getAllByText("5/14")).toHaveLength(2)
    expect(within(banner).getByText(/more than 36 hours/)).toBeInTheDocument()
    expect(within(banner).getAllByText(/not computed/)).toHaveLength(9)
    expect(screen.getByText("Incomplete")).toBeInTheDocument()
    await expectNoAxeViolations()
  })

  it("explains how to start the job when there is no data", async () => {
    renderParity(emptyReport)
    expect(
      await screen.findByRole("heading", { name: "No parity data yet" }),
    ).toBeInTheDocument()
    expect(
      screen.getByText("docker compose --profile parity up -d parity"),
    ).toBeInTheDocument()
    expect(screen.queryByRole("table")).not.toBeInTheDocument()
    await expectNoAxeViolations()
  })

  it("offers a retry when the request fails", async () => {
    let calls = 0
    installApi({
      "GET /me": me,
      "GET /projects/p1/parity": () => {
        calls += 1
        return calls === 1
          ? apiError(503, "unavailable", "Event storage is unavailable.")
          : passingReport
      },
    })
    renderDashboard("/settings/migration?project=p1")
    const alert = await screen.findByRole("alert")
    await userEvent.click(
      within(alert).getByRole("button", { name: "Try again" }),
    )
    expect(
      await screen.findByRole("region", { name: "Gate passed" }),
    ).toBeInTheDocument()
  })

  it("links back to Settings", async () => {
    renderParity(passingReport)
    const crumbs = await screen.findByRole("navigation", { name: "Breadcrumb" })
    expect(
      within(crumbs).getByRole("link", { name: "Settings" }),
    ).toHaveAttribute("href", expect.stringContaining("/settings"))
  })

  it("marks only Migration as the current page in the navigation", async () => {
    renderParity(passingReport)
    const nav = await screen.findByRole("navigation", { name: "Dashboard" })
    expect(
      within(nav).getByRole("link", { name: "Migration" }),
    ).toHaveAttribute("aria-current", "page")
    expect(
      within(nav).getByRole("link", { name: "Settings" }),
    ).not.toHaveAttribute("aria-current")
  })

  it("shows the project ID to configure in the empty state", async () => {
    renderParity(emptyReport)
    const empty = await screen.findByRole("region", {
      name: "No parity data yet",
    })
    expect(within(empty).getByText("p1")).toBeInTheDocument()
  })
})

describe("parity helpers", () => {
  it("formats signed differences", () => {
    expect(formatDiff(0.0312)).toBe("+3.1%")
    expect(formatDiff(-0.005)).toBe("−0.5%")
    expect(formatDiff(0.0001)).toBe("0.0%")
    expect(formatDiff(-0.02, false)).toBe("2.0%")
    expect(formatDiff(Number.NaN)).toBe("–")
  })

  it("lists every window day across a month boundary", () => {
    expect(windowDays({ from: "2026-10-30", to: "2026-11-02" })).toEqual([
      "2026-10-30",
      "2026-10-31",
      "2026-11-01",
      "2026-11-02",
    ])
    expect(windowDays(null)).toEqual([])
  })

  it("breaks the sparkline on missing days and clips outliers", () => {
    const days = ["2026-11-26", "2026-11-27", "2026-11-28"]
    const daily = [
      {
        day: "2026-11-26",
        source_count: 100,
        path_count: 100,
        diff_ratio: 0,
        within: true,
      },
      {
        day: "2026-11-28",
        source_count: 100,
        path_count: 200,
        diff_ratio: 1,
        within: false,
      },
    ]
    const { points, path, bandTop, bandBottom, zero } = sparkGeometry(
      days,
      daily,
      0.02,
    )
    expect(points.map((p) => p.y === null)).toEqual([false, true, false])
    expect(points[2]?.clipped).toBe(true)
    expect(path.match(/M/g)).toHaveLength(2)
    expect(bandTop).toBeLessThan(zero)
    expect(bandBottom).toBeGreaterThan(zero)
    expect(sparkSummary(days, daily, 0.02)).toBe(
      "Daily difference: 1 of 3 days within ±2.0%, largest difference +100.0% on Nov 28, 1 days not computed.",
    )
  })

  it("mentions days with Path events and no Mixpanel events", () => {
    const event = parityEvent("x", 1, 0, (i) => (i === 0 ? 4 : 0), { days: 2 })
    expect(sparkSummary(["2026-11-27", "2026-11-28"], event.daily, 0.02)).toBe(
      "Daily difference: 1 of 2 days within ±2.0%, 1 days with Path events but none in Mixpanel.",
    )
  })
})
