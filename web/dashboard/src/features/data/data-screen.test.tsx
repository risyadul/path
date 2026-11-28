import { expectNoAxeViolations } from "@/test/a11y"
import {
  apiError,
  defined,
  installApi,
  jsonBody,
  me,
  requests,
} from "@/test/api"
import { renderDashboard } from "@/test/render"
import { screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, describe, expect, it, vi } from "vitest"

const ID = "77777777-7777-4777-8777-000000000001"

const pickup = {
  id: ID,
  name: "Pickup tapped",
  description: "The pickup card on Home",
  rule: {
    version: 1,
    match: "all",
    conditions: [
      { field: "event", op: "eq", value: "$tap" },
      { field: "screen_name", op: "eq", value: "Home" },
      {
        field: "element_selector",
        op: "matches_selector",
        value: "CardView#cvPickup",
      },
    ],
  },
  created_at: "2026-11-20T08:00:00Z",
  updated_at: "2026-11-20T08:00:00Z",
}

const definedNames = {
  names: [
    {
      event: "Pickup tapped",
      type: "defined",
      kind: "defined",
      defined_event_id: ID,
      count_30d: 310,
      last_seen: "2026-11-29T08:10:44.000Z",
    },
  ],
}

const rawNames = {
  names: [
    {
      event: "$tap",
      type: "autocapture",
      kind: "event",
      count_30d: 5120,
      last_seen: "2026-11-29T08:15:02.120Z",
    },
    {
      event: "Order Created",
      type: "track",
      kind: "event",
      count_30d: 1204,
      last_seen: "2026-11-29T08:15:02.120Z",
    },
  ],
}

const days = Array.from({ length: 30 }, (_, index) => ({
  date: `2026-${index < 1 ? "10-31" : `11-${String(index).padStart(2, "0")}`}`,
  count: index % 5,
}))

const preview = {
  total: days.reduce((sum, day) => sum + day.count, 0),
  days,
  samples: [
    {
      event_id: "019c9000-d100-7000-8000-000000000101",
      event: "$tap",
      type: "autocapture",
      timestamp: "2026-11-29T08:10:44.000Z",
      screen_name: "Home",
      selector: "[root]>LinearLayout:eq(0)>CardView:eq(2)#cvPickup",
      path_id: null,
      target_text: "Book pickup",
      target_class: "CardView",
      target_res_id: "cvPickup",
    },
  ],
}

function serve(overrides: Record<string, unknown> = {}) {
  return installApi({
    "GET /me": me,
    "GET /projects/p1/defined-events": { defined_events: [pickup] },
    "GET /projects/p1/event-names": (url: URL) =>
      url.searchParams.get("kind") === "defined" ? definedNames : rawNames,
    "POST /projects/p1/defined-events/preview": preview,
    ...overrides,
  })
}

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe("Data screen", () => {
  it("lists defined events and event names with volume and last seen", async () => {
    serve()
    renderDashboard("/data?project=p1")

    const definedList = await screen.findByRole("list", {
      name: "Defined events",
    })
    const row = within(definedList).getByRole("button", {
      name: /Pickup tapped, 310 in 30 days/,
    })
    expect(row).toHaveTextContent("selector ≈ CardView#cvPickup")
    const names = await screen.findByRole("list", { name: "Event names" })
    expect(within(names).getAllByRole("listitem")).toHaveLength(2)
    expect(within(names).getByText("5,120")).toBeInTheDocument()
    // Only taps and screens offer "Define".
    expect(
      within(names).getAllByRole("button", { name: /^Define an event from/ }),
    ).toHaveLength(1)
    await expectNoAxeViolations()
  })

  it("searches definitions locally and names on the server", async () => {
    const fetch = serve()
    const user = userEvent.setup()
    renderDashboard("/data?project=p1")
    await screen.findByRole("list", { name: "Defined events" })

    await user.type(
      screen.getByRole("searchbox", {
        name: "Search defined events and event names",
      }),
      "order",
    )
    expect(
      await screen.findByText("No defined event matches “order”."),
    ).toBeInTheDocument()
    await waitFor(() => {
      expect(
        requests(fetch).some(
          ({ url }) =>
            url.searchParams.get("kind") === "event" &&
            url.searchParams.get("search") === "order",
        ),
      ).toBe(true)
    })
  })

  it("previews a pre-filled rule and saves it", async () => {
    const draft = {
      name: "Tap · Book pickup · Home",
      rule: pickup.rule,
    }
    const fetch = serve({
      "POST /projects/p1/defined-events": (_url: URL, init: RequestInit) =>
        Response.json(
          {
            ...pickup,
            id: "77777777-7777-4777-8777-000000000002",
            ...(jsonBody(init) as object),
          },
          { status: 201 },
        ),
    })
    const user = userEvent.setup()
    renderDashboard(
      `/data?project=p1&draft=${encodeURIComponent(JSON.stringify(draft))}`,
    )

    const drawer = await screen.findByRole("dialog", {
      name: "New defined event",
    })
    expect(within(drawer).getByLabelText("Name")).toHaveValue(draft.name)
    expect(within(drawer).getByLabelText("Condition 3 value")).toHaveValue(
      "CardView#cvPickup",
    )
    expect(
      await within(drawer).findByText("matching events in the last 30 days"),
    ).toBeInTheDocument()
    expect(within(drawer).getByRole("img")).toHaveAccessibleName(
      /60 matches over 30 days/,
    )
    const samples = within(drawer).getByRole("table", {
      name: "Newest matching events",
    })
    expect(within(samples).getByText("Book pickup")).toBeInTheDocument()
    expect(
      within(samples).getByText(
        "[root]>LinearLayout:eq(0)>CardView:eq(2)#cvPickup",
      ),
    ).toBeInTheDocument()
    await expectNoAxeViolations()

    await user.click(
      within(drawer).getByRole("button", { name: "Save defined event" }),
    )
    await waitFor(() => {
      expect(
        screen.queryByRole("dialog", { name: "New defined event" }),
      ).not.toBeInTheDocument()
    })
    const saved = defined(
      requests(fetch).find(
        ({ method, url }) =>
          method === "POST" && url.pathname.endsWith("/defined-events"),
      ),
      "save request",
    )
    expect(saved.headers.get("X-Path-CSRF")).toBe("1")
    expect(saved.body).toEqual({
      name: draft.name,
      description: "",
      rule: pickup.rule,
    })
  })

  it("edits a condition and previews the new rule", async () => {
    const fetch = serve()
    const user = userEvent.setup()
    renderDashboard(`/data?project=p1&edit=${ID}`)

    const drawer = await screen.findByRole("dialog", {
      name: "Edit defined event",
    })
    await within(drawer).findByText("matching events in the last 30 days")
    const value = within(drawer).getByLabelText("Condition 2 value")
    await user.clear(value)
    expect(
      await within(drawer).findByText(
        "Fill in every condition to see which events match.",
      ),
    ).toBeInTheDocument()
    await user.type(value, "Orders")
    await waitFor(() => {
      const bodies = requests(fetch)
        .filter(({ url }) => url.pathname.endsWith("/preview"))
        .map(({ body }) => JSON.stringify(body))
      expect(bodies.some((body) => body.includes('"Orders"'))).toBe(true)
    })
  })

  it("shows the API's reason when a rule is invalid", async () => {
    serve({
      "POST /projects/p1/defined-events/preview": apiError(
        400,
        "invalid_request",
        'rule.conditions[2].value is not a valid selector: segment 1 ("*") needs a class name',
      ),
    })
    renderDashboard(`/data?project=p1&edit=${ID}`)
    const drawer = await screen.findByRole("dialog", {
      name: "Edit defined event",
    })
    expect(await within(drawer).findByRole("alert")).toHaveTextContent(
      "is not a valid selector",
    )
  })

  it("lets viewers preview but not save", async () => {
    serve({
      "GET /me": {
        ...me,
        projects: me.projects.map((project) => ({
          ...project,
          role: "viewer",
        })),
      },
    })
    renderDashboard(`/data?project=p1&edit=${ID}`)
    const drawer = await screen.findByRole("dialog", {
      name: "Edit defined event",
    })
    await within(drawer).findByText("matching events in the last 30 days")
    expect(
      within(drawer).getByText("Viewers can preview rules but not save them."),
    ).toBeInTheDocument()
    expect(
      within(drawer).queryByRole("button", { name: /^Save/ }),
    ).not.toBeInTheDocument()
    expect(
      within(drawer).queryByRole("button", { name: "Delete" }),
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole("button", { name: "New defined event" }),
    ).not.toBeInTheDocument()
  })

  it("deletes after confirmation", async () => {
    const fetch = serve({ [`DELETE /projects/p1/defined-events/${ID}`]: null })
    const user = userEvent.setup()
    renderDashboard(`/data?project=p1&edit=${ID}`)
    const drawer = await screen.findByRole("dialog", {
      name: "Edit defined event",
    })
    await user.click(within(drawer).getByRole("button", { name: "Delete" }))
    await user.click(within(drawer).getByRole("button", { name: "Delete" }))
    await waitFor(() => {
      expect(requests(fetch).some(({ method }) => method === "DELETE")).toBe(
        true,
      )
    })
  })
})
