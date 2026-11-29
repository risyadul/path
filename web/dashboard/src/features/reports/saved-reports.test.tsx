import { CSRF_HEADER } from "@/lib/api"
import type { SavedReport } from "@/lib/api/reports"
import { expectNoAxeViolations } from "@/test/a11y"
import { installApi, jsonBody, me, requests } from "@/test/api"
import { insightsResult } from "@/test/fixtures"
import { renderDashboard } from "@/test/render"
import { screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { stableStringify } from "./saved-reports"

const series = [{ event: "Order Created", measure: "total" }]
const url = `/insights?project=p1&range=7d&series=${encodeURIComponent(JSON.stringify(series))}`

function serveReports(initial: SavedReport[] = []) {
  let reports = [...initial]
  let next = 1
  const save = (body: unknown, id: string): SavedReport => {
    const input = body as Pick<SavedReport, "name" | "kind" | "query">
    const report = { id, ...input, updated_at: "2026-11-29T04:00:00Z" }
    reports = [report, ...reports.filter((item) => item.id !== id)]
    return report
  }
  const fetch = installApi({
    "GET /me": me,
    "POST /projects/p1/insights": insightsResult,
    "GET /projects/p1/reports": () => ({ reports }),
    "POST /projects/p1/reports": (_url: URL, init?: RequestInit) =>
      save(jsonBody(init), `r${String(next++)}`),
    "PUT /projects/p1/reports/r1": (_url: URL, init?: RequestInit) =>
      save(jsonBody(init), "r1"),
  })
  const writes = () =>
    requests(fetch)
      .filter(({ method }) => method === "POST" || method === "PUT")
      .filter(({ url }) => url.pathname.includes("/reports"))
      .map(({ method, url, headers, body }) => ({
        method,
        path: url.pathname,
        csrf: headers.get(CSRF_HEADER),
        body,
      }))
  return { fetch, writes }
}

beforeEach(() => {
  vi.spyOn(window, "scrollTo").mockImplementation(() => undefined)
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe("saved reports", () => {
  it("saves, tracks changes, updates and saves a copy", async () => {
    const { writes } = serveReports()
    const user = userEvent.setup()
    const { router } = renderDashboard(url)
    await screen.findByRole("table")

    await user.click(screen.getByRole("button", { name: "Save" }))
    const dialog = await screen.findByRole("dialog", { name: "Save report" })
    await user.type(
      within(dialog).getByRole("textbox", { name: "Name" }),
      "Weekly orders",
    )
    await user.click(
      within(dialog).getByRole("button", { name: "Save report" }),
    )

    await waitFor(() => {
      expect(router.state.location.search).toMatchObject({ report: "r1" })
    })
    expect(writes()).toEqual([
      {
        method: "POST",
        path: "/api/v1/projects/p1/reports",
        csrf: "1",
        body: {
          name: "Weekly orders",
          kind: "insights",
          query: { range: "7d", series },
        },
      },
    ])
    expect(await screen.findByText("Weekly orders")).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Saved" })).toBeDisabled()

    // Editing the query marks the report as changed.
    await user.click(screen.getByRole("radio", { name: "Bar" }))
    expect(await screen.findByText("Unsaved changes")).toBeInTheDocument()
    await user.click(screen.getByRole("button", { name: "Save" }))
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "Saved" })).toBeDisabled()
    })
    expect(writes()[1]).toEqual({
      method: "PUT",
      path: "/api/v1/projects/p1/reports/r1",
      csrf: "1",
      body: {
        name: "Weekly orders",
        kind: "insights",
        query: { range: "7d", series, chart: "bar" },
      },
    })

    await user.click(screen.getByRole("button", { name: "Save as…" }))
    const copy = await screen.findByRole("dialog", {
      name: "Save as a new report",
    })
    expect(within(copy).getByRole("textbox", { name: "Name" })).toHaveValue(
      "Weekly orders (copy)",
    )
    await user.click(within(copy).getByRole("button", { name: "Save report" }))
    await waitFor(() => {
      expect(router.state.location.search).toMatchObject({ report: "r2" })
    })
    expect(writes()).toHaveLength(3)
  })

  it("opens a saved report of the same kind and restores its query", async () => {
    serveReports([
      {
        id: "f1",
        name: "Checkout funnel",
        kind: "funnels",
        query: { steps: [{ event: "A" }, { event: "B" }] },
        updated_at: "2026-11-20T00:00:00Z",
      },
      {
        id: "i9",
        name: "Refunds by OS",
        kind: "insights",
        // Stored in a different key order, as Postgres JSONB returns it.
        query: {
          series: [{ measure: "uniques", event: "Order Refunded" }],
          breakdown: { key: "os_name", kind: "context" },
          range: "3m",
        },
        updated_at: "2026-11-21T00:00:00Z",
      },
    ])
    const user = userEvent.setup()
    const { router } = renderDashboard(url)
    await screen.findByRole("table")

    await user.click(
      screen.getByRole("button", { name: "Open a saved report" }),
    )
    const listbox = await screen.findByRole("listbox", {
      name: "Search saved reports",
    })
    expect(
      await within(listbox).findByRole("option", { name: /Refunds by OS/ }),
    ).toBeInTheDocument()
    expect(
      within(listbox).queryByRole("option", { name: /Checkout funnel/ }),
    ).not.toBeInTheDocument()
    await user.keyboard("{Enter}")

    await waitFor(() => {
      expect(router.state.location.search).toEqual({
        project: "p1",
        report: "i9",
        range: "3m",
        series: [{ event: "Order Refunded", measure: "uniques" }],
        breakdown: { kind: "context", key: "os_name" },
      })
    })
    expect(await screen.findByText("Refunds by OS")).toBeInTheDocument()
    expect(screen.queryByText("Unsaved changes")).not.toBeInTheDocument()
    await expectNoAxeViolations()
  })

  it("explains when the account may not change saved reports", async () => {
    installApi({
      "GET /me": me,
      "POST /projects/p1/insights": insightsResult,
      "POST /projects/p1/reports": Response.json(
        { code: "forbidden", message: "forbidden" },
        { status: 403 },
      ),
    })
    const user = userEvent.setup()
    const { router } = renderDashboard(url)
    await screen.findByRole("table")
    await user.click(screen.getByRole("button", { name: "Save" }))
    const dialog = await screen.findByRole("dialog", { name: "Save report" })
    await user.type(
      within(dialog).getByRole("textbox", { name: "Name" }),
      "Mine",
    )
    await user.click(
      within(dialog).getByRole("button", { name: "Save report" }),
    )
    expect(
      await screen.findByText(
        /You can open this project's reports but not change them/,
      ),
    ).toBeInTheDocument()
    expect(router.state.location.search).not.toHaveProperty("report")
  })

  it("explains the saved report limit instead of blaming the connection", async () => {
    installApi({
      "GET /me": me,
      "POST /projects/p1/insights": insightsResult,
      "POST /projects/p1/reports": Response.json(
        { code: "report_limit", message: "limit" },
        { status: 409 },
      ),
    })
    const user = userEvent.setup()
    renderDashboard(url)
    await screen.findByRole("table")
    await user.click(screen.getByRole("button", { name: "Save" }))
    const dialog = await screen.findByRole("dialog", { name: "Save report" })
    await user.type(
      within(dialog).getByRole("textbox", { name: "Name" }),
      "Mine",
    )
    await user.click(
      within(dialog).getByRole("button", { name: "Save report" }),
    )
    expect(
      await screen.findByText(/already has 1,000 saved reports/),
    ).toBeInTheDocument()
    expect(screen.queryByText(/Check your connection/)).not.toBeInTheDocument()
  })

  it("says why saving is not possible yet", async () => {
    serveReports()
    renderDashboard("/insights?project=p1")
    const save = await screen.findByRole("button", { name: "Save" })
    expect(save).toBeDisabled()
    expect(save).toHaveAttribute("title", "Choose an event before saving")
  })

  it("compares queries by content, not key order", () => {
    expect(stableStringify({ b: [{ y: 1, x: 2 }], a: "1", c: undefined })).toBe(
      stableStringify({ a: "1", b: [{ x: 2, y: 1 }] }),
    )
  })
})
