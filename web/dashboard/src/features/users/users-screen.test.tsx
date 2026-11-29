import { expectNoAxeViolations } from "@/test/a11y"
import {
  apiError,
  defined,
  installApi,
  installLayout,
  makeEvent,
  me,
  requests,
} from "@/test/api"
import { person, personSummaries } from "@/test/fixtures"
import { renderDashboard } from "@/test/render"
import type { PersonSummary } from "@/lib/api/persons"
import { act, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { flattenEntries } from "./person-screen"

let restoreLayout: () => void

beforeEach(() => {
  vi.spyOn(window, "scrollTo").mockImplementation(() => undefined)
  restoreLayout = installLayout()
})

afterEach(() => {
  restoreLayout()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

const many = (offset: number, count: number): PersonSummary[] =>
  Array.from({ length: count }, (_, index) => ({
    person_id: `p-${String(offset + index).padStart(4, "0")}`,
    user_id: `u_${String(offset + index)}`,
    first_seen: "2026-11-01T00:00:00Z",
    last_seen: "2026-11-29T00:00:00Z",
    event_count: offset + index,
  }))

const personsParams = (fetch: ReturnType<typeof installApi>) =>
  requests(fetch)
    .map(({ url }) => url)
    .filter(({ pathname }) => pathname.endsWith("/persons"))
    .map(({ searchParams }) => Object.fromEntries(searchParams))

describe("Users screen", () => {
  it("lists people with first and last seen and links to their page", async () => {
    installApi({
      "GET /me": me,
      "GET /projects/p1/persons": {
        persons: personSummaries,
        next_cursor: null,
      },
    })
    renderDashboard("/users?project=p1")

    const list = await screen.findByRole("list", {
      name: "Users, most recently active first",
    })
    const links = within(list).getAllByRole("link")
    expect(links).toHaveLength(2)
    expect(links[0]).toHaveTextContent("u_40210")
    expect(links[0]).toHaveTextContent("1,204")
    expect(links[0]).toHaveAttribute(
      "href",
      `/users/${personSummaries[0]?.person_id ?? ""}?project=p1`,
    )
    expect(links[1]).toHaveTextContent("Anonymous 66667777")
    expect(screen.getByText("2 people")).toBeInTheDocument()
  })

  it("searches through the URL and pages with the cursor", async () => {
    const fetch = installApi({
      "GET /me": me,
      "GET /projects/p1/persons": (url: URL) =>
        url.searchParams.get("cursor") === "c1"
          ? { persons: many(50, 10), next_cursor: null }
          : { persons: many(0, 50), next_cursor: "c1" },
    })
    const user = userEvent.setup()
    const { router } = renderDashboard("/users?project=p1")
    await screen.findByRole("list", { name: /Users/ })

    expect(screen.getByText("50 people loaded")).toBeInTheDocument()
    expect(
      screen.getByRole("button", { name: "Load more" }),
    ).toBeInTheDocument()
    expect(personsParams(fetch)).toEqual([{ limit: "50" }])

    // The list is virtualised; scrolling near its end loads the next page.
    const scroller = screen.getByTestId("person-scroller")
    act(() => {
      scroller.scrollTop = 800
      scroller.dispatchEvent(new Event("scroll"))
    })
    await waitFor(() => {
      expect(personsParams(fetch)).toEqual([
        { limit: "50" },
        { limit: "50", cursor: "c1" },
      ])
    })
    expect(await screen.findByText("60 people")).toBeInTheDocument()
    expect(
      screen.queryByRole("button", { name: "Load more" }),
    ).not.toBeInTheDocument()

    await user.type(
      screen.getByRole("searchbox", { name: "Search by user ID or device ID" }),
      "u_4",
    )
    await waitFor(() => {
      expect(router.state.location.search).toEqual({ project: "p1", q: "u_4" })
    })
    await waitFor(() => {
      expect(personsParams(fetch)).toContainEqual({
        limit: "50",
        search: "u_4",
      })
    })
  })

  it("says when nobody matches", async () => {
    installApi({
      "GET /me": me,
      "GET /projects/p1/persons": { persons: [], next_cursor: null },
    })
    renderDashboard("/users?project=p1&q=nobody")
    expect(
      await screen.findByText("Nobody matches “nobody”."),
    ).toBeInTheDocument()
    expect(screen.getByRole("searchbox")).toHaveValue("nobody")
  })

  it("explains that a project is too large to list everyone", async () => {
    installApi({
      "GET /me": me,
      "GET /projects/p1/persons": apiError(422, "query_too_expensive"),
    })
    renderDashboard("/users?project=p1")
    const alert = await screen.findByRole("alert")
    expect(alert).toHaveTextContent(/too many people to list them all yet/)
    expect(alert).toHaveTextContent(/Search for a user ID or device ID/)
    expect(alert).not.toHaveTextContent(/date range/)
  })

  it("has no detectable accessibility problems", async () => {
    installApi({
      "GET /me": me,
      "GET /projects/p1/persons": {
        persons: personSummaries,
        next_cursor: null,
      },
    })
    renderDashboard("/users?project=p1")
    await screen.findByRole("list", { name: /Users/ })
    await expectNoAxeViolations()
  })
})

describe("Person page", () => {
  const base = `/projects/p1/persons/${person.person_id}`
  const older = makeEvent({ event: "Signed Up" })
  const newer = makeEvent({ event: "Order Created" })

  function serve() {
    return installApi({
      "GET /me": me,
      [`GET ${base}`]: person,
      [`GET ${base}/events`]: (url: URL) =>
        url.searchParams.get("before") === "c1"
          ? { events: [older], next_cursor: null }
          : { events: [newer], next_cursor: "c1" },
    })
  }

  it("shows the profile and the activity stream, loading older events", async () => {
    const fetch = serve()
    const user = userEvent.setup()
    renderDashboard(`/users/${person.person_id}?project=p1`)

    expect(
      await screen.findByRole("heading", { name: "u_40210", level: 1 }),
    ).toBeInTheDocument()
    const profile = screen.getByRole("complementary", { name: "Profile" })
    expect(
      within(profile).getByText(person.anonymous_ids[1] ?? ""),
    ).toBeInTheDocument()
    expect(within(profile).getByText("app version")).toBeInTheDocument()
    expect(within(profile).getByText("2.14.0")).toBeInTheDocument()
    expect(within(profile).getByText("pro")).toBeInTheDocument()

    const list = await screen.findByRole("list", {
      name: "Events, newest first",
    })
    expect(within(list).getAllByRole("button")).toHaveLength(1)
    await user.click(screen.getByRole("button", { name: "Load older events" }))
    await waitFor(() => {
      expect(
        within(list)
          .getAllByRole("button")
          .map((row) => row.textContent),
      ).toEqual([
        expect.stringContaining("Order Created"),
        expect.stringContaining("Signed Up"),
      ])
    })
    expect(screen.getByText("Start of activity")).toBeInTheDocument()
    expect(
      requests(fetch)
        .map(({ url }) => url)
        .filter(({ pathname }) => pathname.endsWith("/events"))
        .map(({ searchParams }) => searchParams.get("before")),
    ).toEqual([null, "c1"])

    // Rows expand like on Live.
    await user.click(defined(within(list).getAllByRole("button")[0]))
    expect(
      screen.getByRole("region", { name: "Order Created details" }),
    ).toBeInTheDocument()
    await expectNoAxeViolations()
  })

  it("explains a person who is not in the project", async () => {
    installApi({ "GET /me": me })
    renderDashboard("/users/missing?project=p1")
    expect(
      await screen.findByRole("heading", { name: "User not found" }),
    ).toBeInTheDocument()
    expect(screen.getByRole("link", { name: "All users" })).toHaveAttribute(
      "href",
      "/users?project=p1",
    )
  })

  it("flattens nested context for display", () => {
    expect(
      flattenEntries({
        app: { version: "1", build: "" },
        locale: "id",
        n: null,
      }),
    ).toEqual([
      ["app version", "1"],
      ["locale", "id"],
    ])
  })
})
