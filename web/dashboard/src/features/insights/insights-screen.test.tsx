import { expectNoAxeViolations } from "@/test/a11y"
import { defined, installApi, me, requests } from "@/test/api"
import { insightsResult, insightsWithCompare } from "@/test/fixtures"
import { renderDashboard } from "@/test/render"
import { screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

const names = {
  names: [
    { event: "Home", type: "screen", count_30d: 9_000, last_seen: null },
    {
      event: "Order Created",
      type: "track",
      count_30d: 1_204,
      last_seen: null,
    },
    { event: "Order Refunded", type: "track", count_30d: 12, last_seen: null },
  ],
}

const seriesParam = encodeURIComponent(
  JSON.stringify([
    { event: "Order Created", measure: "total" },
    { event: "Cart Viewed", measure: "uniques" },
  ]),
)
const url = `/insights?project=p1&from=2026-11-01&to=2026-11-04&series=${seriesParam}`

const bodies = (fetch: ReturnType<typeof installApi>, path: string) =>
  requests(fetch)
    .filter(({ url }) => url.pathname.endsWith(path))
    .map(({ body }) => body)

beforeEach(() => {
  vi.spyOn(window, "scrollTo").mockImplementation(() => undefined)
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe("Insights screen", () => {
  it("teaches how to start when no event is chosen", async () => {
    const fetch = installApi({ "GET /me": me })
    renderDashboard("/insights?project=p1")
    expect(
      await screen.findByRole("heading", {
        name: "Choose an event to see how often it happens",
      }),
    ).toBeInTheDocument()
    expect(bodies(fetch, "/insights")).toEqual([])
  })

  it("queries the URL's series and shows totals in the legend and the table", async () => {
    const fetch = installApi({
      "GET /me": me,
      "POST /projects/p1/insights": insightsResult,
    })
    renderDashboard(url)

    const legend = await screen.findByRole("list", {
      name: "Series in the chart",
    })
    expect(bodies(fetch, "/insights")).toEqual([
      {
        date_from: "2026-11-01",
        date_to: "2026-11-04",
        granularity: "day",
        series: [
          { event: "Order Created", measure: "total", filters: [] },
          { event: "Cart Viewed", measure: "uniques", filters: [] },
        ],
        breakdown: null,
        filters: [],
        compare: false,
      },
    ])
    const [first] = within(legend).getAllByRole("button")
    expect(first).toHaveAccessibleName(
      "A Order Created · Total events, total 100. Shown in chart",
    )

    const table = screen.getByRole("table")
    const rows = within(table).getAllByRole("row")
    expect(rows[0]).toHaveTextContent(/SeriesTotalNov 1Nov 2Nov 3Nov 4/)
    expect(rows[1]).toHaveTextContent(
      /Order Created · Total events100102030\s*40/,
    )
    expect(
      screen.getByRole("img", {
        name: /^Line chart of 2 series by day, Nov 1 – Nov 4, 2026/,
      }),
    ).toBeInTheDocument()

    // Hiding a series in the legend keeps it in the table.
    const user = userEvent.setup()
    await user.click(defined(first))
    expect(first).toHaveAttribute("aria-pressed", "false")
    expect(screen.getByRole("img", { name: /of 1 series/ })).toBeInTheDocument()
  })

  it("shows the previous period and the change when comparing", async () => {
    installApi({
      "GET /me": me,
      "POST /projects/p1/insights": insightsWithCompare,
    })
    renderDashboard(`${url}&compare=true`)
    const table = await screen.findByRole("table")
    const rows = within(table).getAllByRole("row")
    expect(rows[0]).toHaveTextContent(/TotalPreviousChange/)
    expect(rows[1]).toHaveTextContent(/10080▲up25\.0%/)
    expect(rows[2]).toHaveTextContent(/no earlier data/)
  })

  it("writes query bar and builder changes to the URL", async () => {
    installApi({ "GET /me": me, "POST /projects/p1/insights": insightsResult })
    const user = userEvent.setup()
    const { router } = renderDashboard(url)
    await screen.findByRole("table")

    await user.click(screen.getByRole("radio", { name: "Last 7 days" }))
    await user.click(screen.getByRole("radio", { name: "Week" }))
    await user.click(
      screen.getByRole("button", { name: "Compare to previous period" }),
    )
    await user.click(screen.getByRole("radio", { name: "Bar" }))
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Series B measure" }),
      "per_user",
    )
    await user.click(screen.getByRole("button", { name: "Remove series A" }))

    await waitFor(() => {
      expect(router.state.location.search).toEqual({
        project: "p1",
        range: "7d",
        granularity: "week",
        compare: true,
        chart: "bar",
        series: [{ event: "Cart Viewed", measure: "per_user" }],
      })
    })
  })

  it("picks an event with the keyboard from a searchable, grouped list", async () => {
    const fetch = installApi({
      "GET /me": me,
      "GET /projects/p1/event-names": (requestUrl: URL) => {
        const needle =
          requestUrl.searchParams.get("search")?.toLowerCase() ?? ""
        return {
          names: names.names.filter(({ event }) =>
            event.toLowerCase().includes(needle),
          ),
        }
      },
    })
    const user = userEvent.setup()
    const { router } = renderDashboard("/insights?project=p1")

    const trigger = await screen.findByRole("button", {
      name: "First event: none chosen",
    })
    trigger.focus()
    await user.keyboard("{Enter}")
    const box = await screen.findByRole("combobox", {
      name: "Search first event",
    })
    expect(box).toHaveFocus()

    const listbox = screen.getByRole("listbox", { name: "Search first event" })
    expect(
      await within(listbox).findByRole("group", { name: "Tracked events" }),
    ).toBeInTheDocument()
    expect(
      within(listbox).getByRole("group", { name: "Screens" }),
    ).toBeInTheDocument()
    // Tracked events come first; the first option is highlighted.
    expect(box).toHaveAttribute(
      "aria-activedescendant",
      within(listbox).getByRole("option", { name: /Order Created/ }).id,
    )

    await user.type(box, "order")
    await waitFor(() => {
      expect(
        requests(fetch).some(
          ({ url }) => url.searchParams.get("search") === "order",
        ),
      ).toBe(true)
    })

    await user.keyboard("{ArrowDown}")
    expect(box).toHaveAttribute(
      "aria-activedescendant",
      within(listbox).getByRole("option", { name: /Order Refunded/ }).id,
    )
    await waitFor(() => {
      expect(
        within(listbox).queryByRole("option", { name: /Home/ }),
      ).not.toBeInTheDocument()
    })
    await user.keyboard("{ArrowUp}{ArrowDown}")
    await user.keyboard("{Enter}")

    await waitFor(() => {
      expect(router.state.location.search).toMatchObject({
        series: [{ event: "Order Refunded", measure: "total" }],
      })
    })
    expect(screen.queryByRole("listbox")).not.toBeInTheDocument()
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Series A event: Order Refunded" }),
      ).toBeInTheDocument()
    })
  })

  it("closes the picker with Escape and returns focus to its trigger", async () => {
    installApi({ "GET /me": me, "GET /projects/p1/event-names": names })
    const user = userEvent.setup()
    renderDashboard("/insights?project=p1")
    const trigger = await screen.findByRole("button", {
      name: "First event: none chosen",
    })
    await user.click(trigger)
    await screen.findByRole("combobox", { name: "Search first event" })
    await user.keyboard("{Escape}")
    await waitFor(() => {
      expect(screen.queryByRole("listbox")).not.toBeInTheDocument()
    })
    expect(trigger).toHaveFocus()
  })

  it("adds a global filter from the property picker", async () => {
    installApi({
      "GET /me": me,
      "POST /projects/p1/insights": insightsResult,
      "GET /projects/p1/property-keys": {
        keys: [
          { key: "plan", kind: "property" },
          { key: "app_version", kind: "context" },
        ],
      },
    })
    const user = userEvent.setup()
    const { router } = renderDashboard(url)
    await screen.findByRole("table")

    await user.click(
      screen.getByRole("button", {
        name: "Add filter to every event in this report",
      }),
    )
    const box = await screen.findByRole("combobox", {
      name: "Search properties to filter by",
    })
    await user.type(box, "app")
    await user.keyboard("{Enter}")
    const value = await screen.findByRole("textbox", { name: "Value" })
    await waitFor(() => {
      expect(value).toHaveFocus()
    })
    await user.type(value, "2.14.0{Enter}")

    await waitFor(() => {
      expect(router.state.location.search).toMatchObject({
        filters: [
          { kind: "context", key: "app_version", op: "eq", value: "2.14.0" },
        ],
      })
    })
    expect(
      screen.getByRole("button", {
        name: "Remove filter: App version is 2.14.0",
      }),
    ).toBeInTheDocument()
  })

  it("explains a failed query and retries", async () => {
    let fail = true
    installApi({
      "GET /me": me,
      "POST /projects/p1/insights": () =>
        fail
          ? Response.json({ code: "bad", message: "bad" }, { status: 400 })
          : insightsResult,
    })
    const user = userEvent.setup()
    renderDashboard(url)
    const alert = await screen.findByRole("alert")
    expect(alert).toHaveTextContent("Path couldn't run this query.")
    fail = false
    await user.click(within(alert).getByRole("button", { name: "Try again" }))
    expect(await screen.findByRole("table")).toBeInTheDocument()
  })

  it("asks for a narrower query when one needs too much time or memory", async () => {
    installApi({
      "GET /me": me,
      "POST /projects/p1/insights": Response.json(
        { code: "query_too_expensive", message: "x" },
        { status: 422 },
      ),
    })
    renderDashboard(url)
    const alert = await screen.findByRole("alert")
    expect(alert).toHaveTextContent(
      /Narrow the date range, filters or breakdown/,
    )
  })

  it("has no detectable accessibility problems", async () => {
    installApi({
      "GET /me": me,
      "POST /projects/p1/insights": insightsWithCompare,
    })
    renderDashboard(`${url}&compare=true`)
    await screen.findByRole("table")
    await expectNoAxeViolations()
  })
})
