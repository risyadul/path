import { QueryClient } from "@tanstack/react-query"
import { createMemoryHistory, RouterProvider } from "@tanstack/react-router"
import { act, render, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  expectTypeOf,
  it,
  vi,
} from "vitest"
import { createDashboardRouter } from "@/router"
import type { Route as InsightsRoute } from "@/routes/insights"

const destinations = [
  ["Live", "/live"],
  ["Insights", "/insights"],
  ["Funnels", "/funnels"],
  ["Retention", "/retention"],
  ["Users", "/users"],
  ["Replays", "/replays"],
  ["Heatmaps", "/heatmaps"],
  ["Data", "/data"],
  ["Settings", "/settings"],
] as const

const detailDestinations = [
  ["User", "/users/example", "Users"],
  ["Replay", "/replays/example", "Replays"],
] as const

beforeEach(() => {
  vi.spyOn(window, "scrollTo").mockImplementation(() => undefined)
})

afterEach(() => {
  vi.restoreAllMocks()
})

function renderDashboard(path: string) {
  const history = createMemoryHistory({ initialEntries: [path] })
  const router = createDashboardRouter(new QueryClient(), history)

  const view = render(<RouterProvider router={router} />)

  return { router, unmount: view.unmount }
}

describe("dashboard routing", () => {
  it("replaces the root URL with Live", async () => {
    const { router } = renderDashboard("/")

    expect(
      await screen.findByRole("heading", { name: "Live" }),
    ).toBeInTheDocument()
    expect(router.state.location.pathname).toBe("/live")
    expect(router.history.canGoBack()).toBe(false)
  })

  it("validates search from the Insights URL", async () => {
    const { router } = renderDashboard(
      "/insights?from=2026-11-01&to=2026-11-28&granularity=week",
    )
    expect(
      await screen.findByRole("heading", { name: "Insights" }),
    ).toBeInTheDocument()

    const match = router.state.matches.find(
      ({ routeId }) => routeId === "/insights",
    )
    expect(match?.search).toEqual({
      from: "2026-11-01",
      to: "2026-11-28",
      granularity: "week",
    })
  })

  it.each(destinations)(
    "renders only the %s heading within main at %s",
    async (label, path) => {
      renderDashboard(path)

      const main = await screen.findByRole("main")
      const heading = await within(main).findByRole("heading", {
        name: label,
        level: 1,
      })
      expect([...main.children]).toEqual([heading])
    },
  )

  it("links to all destinations and supports keyboard navigation", async () => {
    const user = userEvent.setup()
    renderDashboard("/live")

    const header = await screen.findByRole("banner")
    const nav = within(header).getByRole("navigation", { name: "Dashboard" })
    const links = within(nav).getAllByRole("link")
    expect(
      links.map((link) => [link.textContent, link.getAttribute("href")]),
    ).toEqual(destinations)
    expect(within(nav).getByRole("link", { name: "Live" })).toHaveAttribute(
      "aria-current",
      "page",
    )

    await waitFor(() => {
      expect(document.title).toBe("Live · Path")
    })
    expect(screen.getByRole("main")).not.toHaveFocus()

    await user.tab()
    expect(screen.getByRole("link", { name: "Skip to content" })).toHaveFocus()
    await user.tab()
    await user.tab()
    expect(within(nav).getByRole("link", { name: "Insights" })).toHaveFocus()
    await user.keyboard("{Enter}")

    expect(
      await screen.findByRole("heading", { name: "Insights" }),
    ).toBeInTheDocument()
    expect(within(nav).getByRole("link", { name: "Insights" })).toHaveAttribute(
      "aria-current",
      "page",
    )
    await waitFor(() => {
      expect(document.title).toBe("Insights · Path")
      expect(screen.getByRole("main")).toHaveFocus()
    })
  })

  it.each(detailDestinations)(
    "keeps the parent current and uses the %s title at %s",
    async (title, path, parent) => {
      renderDashboard(path)

      const main = await screen.findByRole("main")
      const heading = await within(main).findByRole("heading", {
        name: title,
        level: 1,
      })
      expect([...main.children]).toEqual([heading])
      const nav = screen.getByRole("navigation", { name: "Dashboard" })
      expect(within(nav).getByRole("link", { name: parent })).toHaveAttribute(
        "aria-current",
        "page",
      )
      await waitFor(() => {
        expect(document.title).toBe(`${title} · Path`)
      })
    },
  )

  it("keeps focus where it is on search-only navigation", async () => {
    const { router } = renderDashboard("/insights")
    await screen.findByRole("heading", { name: "Insights" })
    const nav = screen.getByRole("navigation", { name: "Dashboard" })
    const insightsLink = within(nav).getByRole("link", { name: "Insights" })
    insightsLink.focus()

    await router.navigate({
      to: "/insights",
      search: { granularity: "week" },
    })

    await waitFor(() => {
      expect(router.state.location.search).toMatchObject({
        granularity: "week",
      })
    })
    expect(insightsLink).toHaveFocus()
  })

  it("round-trips typed Insights search through the URL", async () => {
    expectTypeOf<
      (typeof InsightsRoute)["types"]["fullSearchSchema"]
    >().toEqualTypeOf<{
      from?: string
      to?: string
      granularity: "hour" | "day" | "week" | "month"
    }>()

    const { router, unmount } = renderDashboard("/live")
    await screen.findByRole("heading", { name: "Live" })
    const range = {
      from: "2026-11-01",
      to: "2026-11-28",
      granularity: "week",
    } as const

    act(() => {
      void router.navigate({ to: "/insights", search: range })
    })
    await screen.findByRole("heading", { name: "Insights" })

    const { href, search } = router.history.location
    expect(Object.fromEntries(new URLSearchParams(search))).toEqual(range)

    unmount()
    const restored = renderDashboard(href).router
    await screen.findByRole("heading", { name: "Insights" })
    expect(
      restored.state.matches.find(({ routeId }) => routeId === "/insights")
        ?.search,
    ).toEqual(range)
  })

  it.each(["from", "to"] as const)(
    "drops a lone %s from incoming and newly written Insights URLs",
    async (key) => {
      const date = "2026-11-01"
      const { router } = renderDashboard(
        `/insights?${key}=${date}&granularity=week`,
      )

      await screen.findByRole("heading", { name: "Insights" })
      expect(
        router.state.matches.find(({ routeId }) => routeId === "/insights")
          ?.search,
      ).toEqual({ granularity: "week" })
      expect(new URLSearchParams(router.history.location.search).has(key)).toBe(
        false,
      )

      act(() => {
        void router.navigate({
          to: "/insights",
          search: { [key]: date, granularity: "month" },
        })
      })
      await waitFor(() => {
        const search = new URLSearchParams(router.history.location.search)
        expect(Object.fromEntries(search)).toEqual({ granularity: "month" })
        expect(
          router.state.matches.find(({ routeId }) => routeId === "/insights")
            ?.search,
        ).toEqual({ granularity: "month" })
      })
    },
  )
})
