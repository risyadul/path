import { act, screen, waitFor, within } from "@testing-library/react"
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
import type { InsightsSearch } from "@/features/insights/insights-search"
import type { Route as InsightsRoute } from "@/routes/_app/insights"
import { apiError, installApi, me } from "./api"
import { renderDashboard, searchOf } from "./render"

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

const placeholders = destinations.filter(
  ([label]) => !["Live", "Insights", "Funnels", "Retention"].includes(label),
)

const detailDestinations = [
  ["User", "/users/example", "Users"],
  ["Replay", "/replays/example", "Replays"],
] as const

function signedIn(overrides = {}) {
  return installApi({
    "GET /me": me,
    "GET /projects/:project/events/live": { events: [], next_cursor: null },
    ...overrides,
  })
}

beforeEach(() => {
  vi.spyOn(window, "scrollTo").mockImplementation(() => undefined)
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe("dashboard routing", () => {
  it("replaces the root URL with Live in the first project", async () => {
    signedIn()
    const { router } = renderDashboard("/")

    expect(
      await screen.findByRole("heading", { name: "Live events", level: 1 }),
    ).toBeInTheDocument()
    expect(router.state.location.pathname).toBe("/live")
    expect(searchOf(router)).toEqual({ project: "p1" })
    expect(router.history.canGoBack()).toBe(false)
  })

  it("sends a signed-out visitor to sign-in and remembers the page", async () => {
    installApi({ "GET /me": apiError(401, "unauthorized") })
    const { router } = renderDashboard("/funnels?project=p2")

    expect(
      await screen.findByRole("heading", { name: "Sign in" }),
    ).toBeInTheDocument()
    expect(router.state.location.pathname).toBe("/login")
    expect(searchOf(router)).toEqual({ redirect: "/funnels?project=p2" })
  })

  it("shows a retry when the server cannot be reached", async () => {
    installApi({ "GET /me": apiError(503, "unavailable") })
    renderDashboard("/live")

    const alert = await screen.findByRole("alert")
    expect(alert).toHaveTextContent("Can't reach Path")
    expect(
      within(alert).getByRole("button", { name: "Try again" }),
    ).toBeInTheDocument()
  })

  it("keeps a known project and replaces an unknown one", async () => {
    signedIn()
    const { router, unmount } = renderDashboard("/insights?project=p2")
    await screen.findByRole("heading", { name: "Insights" })
    expect(searchOf(router)).toMatchObject({ project: "p2" })
    expect(
      screen.getByRole("button", { name: /Kopi Nusantara · iOS/ }),
    ).toBeInTheDocument()
    unmount()

    const other = renderDashboard("/insights?project=gone&granularity=week")
    await screen.findByRole("heading", { name: "Insights" })
    expect(searchOf(other.router)).toEqual({
      project: "p1",
      granularity: "week",
    })
  })

  it("switches project from the project menu and keeps the page", async () => {
    signedIn()
    const user = userEvent.setup()
    const { router } = renderDashboard("/retention?project=p1")
    await screen.findByRole("heading", { name: "Retention" })

    await user.click(screen.getByRole("button", { name: /Project/ }))
    await user.click(
      await screen.findByRole("menuitemradio", {
        name: "Kopi Nusantara · iOS",
      }),
    )

    await waitFor(() => {
      expect(searchOf(router)).toEqual({ project: "p2" })
    })
    expect(router.state.location.pathname).toBe("/retention")
  })

  it("explains when the account has no projects", async () => {
    signedIn({ "GET /me": { ...me, projects: [] } })
    renderDashboard("/live")

    expect(
      await screen.findByRole("heading", { name: "No projects yet" }),
    ).toBeInTheDocument()
  })

  it("validates search from the Insights URL", async () => {
    signedIn()
    const { router } = renderDashboard(
      "/insights?project=p1&from=2026-11-01&to=2026-11-28&granularity=week",
    )
    await screen.findByRole("heading", { name: "Insights" })

    const match = router.state.matches.find(
      ({ routeId }) => routeId === "/_app/insights",
    )
    expect(match?.search).toEqual({
      project: "p1",
      from: "2026-11-01",
      to: "2026-11-28",
      granularity: "week",
    })
  })

  it.each(placeholders)(
    "renders only the %s heading within main at %s",
    async (label, path) => {
      signedIn()
      renderDashboard(`${path}?project=p1`)

      const main = await screen.findByRole("main")
      const heading = await within(main).findByRole("heading", {
        name: label,
        level: 1,
      })
      expect([...main.children]).toEqual([heading])
    },
  )

  it("links to all destinations, keeps the project and supports the keyboard", async () => {
    signedIn()
    const user = userEvent.setup()
    renderDashboard("/live?project=p2")

    const nav = await screen.findByRole("navigation", { name: "Dashboard" })
    const links = within(nav).getAllByRole("link")
    expect(
      links.map((link) => [
        link.textContent.replace(/^\d\d/, ""),
        link.getAttribute("href"),
      ]),
    ).toEqual(
      destinations.map(([label, path]) => [label, `${path}?project=p2`]),
    )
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
    expect(screen.getByRole("button", { name: /Project/ })).toHaveFocus()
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
      signedIn()
      renderDashboard(`${path}?project=p1`)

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
    signedIn()
    const { router } = renderDashboard("/insights?project=p1")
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
        project: "p1",
      })
    })
    expect(insightsLink).toHaveFocus()
  })

  it("round-trips typed Insights search through the URL", async () => {
    expectTypeOf<
      (typeof InsightsRoute)["types"]["fullSearchSchema"]
    >().branded.toEqualTypeOf<{ project?: string } & InsightsSearch>()

    signedIn()
    const { router, unmount } = renderDashboard("/live?project=p1")
    await screen.findByRole("heading", { name: "Live events" })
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
    expect(Object.fromEntries(new URLSearchParams(search))).toEqual({
      ...range,
      project: "p1",
    })

    unmount()
    const restored = renderDashboard(href).router
    await screen.findByRole("heading", { name: "Insights" })
    expect(
      restored.state.matches.find(({ routeId }) => routeId === "/_app/insights")
        ?.search,
    ).toEqual({ ...range, project: "p1" })
  })

  it.each(["from", "to"] as const)(
    "drops a lone %s from incoming and newly written Insights URLs",
    async (key) => {
      signedIn()
      const date = "2026-11-01"
      const { router } = renderDashboard(
        `/insights?project=p1&${key}=${date}&granularity=week`,
      )

      await screen.findByRole("heading", { name: "Insights" })
      expect(
        router.state.matches.find(({ routeId }) => routeId === "/_app/insights")
          ?.search,
      ).toEqual({ project: "p1", granularity: "week" })
      expect(new URLSearchParams(router.history.location.search).has(key)).toBe(
        false,
      )

      act(() => {
        void router.navigate({
          to: "/insights",
          search: { [key]: date, granularity: "week" },
        })
      })
      await waitFor(() => {
        const search = new URLSearchParams(router.history.location.search)
        expect(Object.fromEntries(search)).toEqual({
          project: "p1",
          granularity: "week",
        })
      })
    },
  )

  it("signs out and returns to sign-in", async () => {
    const fetch = signedIn({ "POST /auth/logout": null })
    const user = userEvent.setup()
    const { router } = renderDashboard("/data?project=p1")
    await screen.findByRole("heading", { name: "Data" })

    fetch.mockClear()
    installApi({
      "GET /me": apiError(401, "unauthorized"),
      "POST /auth/logout": null,
    })
    await user.click(screen.getByRole("button", { name: "Sign out" }))

    expect(
      await screen.findByRole("heading", { name: "Sign in" }),
    ).toBeInTheDocument()
    expect(router.state.location.pathname).toBe("/login")
  })
})
