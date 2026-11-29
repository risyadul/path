import { expectNoAxeViolations } from "@/test/a11y"
import { installApi, me, requests } from "@/test/api"
import { renderDashboard, searchOf } from "@/test/render"
import {
  chunkResponse,
  heatmap,
  heatmapScreens,
  SESSION_ID,
} from "@/test/replay-fixtures"
import { screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, describe, expect, it, vi } from "vitest"
import { buildRamp } from "./density"
import { screenSize } from "./heatmap-stage"

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

const routes = {
  "GET /me": me,
  "GET /projects/p1/heatmaps/screens": { screens: heatmapScreens },
  "GET /projects/p1/heatmaps": (url: URL) => ({
    ...heatmap,
    screen_name: url.searchParams.get("screen"),
    kind: url.searchParams.get("kind"),
  }),
}

describe("Heatmaps", () => {
  it("opens the most tapped screen and ranks its elements", async () => {
    const fetch = installApi(routes)
    const { router } = renderDashboard("/heatmaps?project=p1")

    await waitFor(() => {
      expect(searchOf(router).screen).toBe("Checkout")
    })
    const screens = screen.getByRole("navigation", { name: "Screens" })
    expect(
      within(screens).getByRole("button", { name: /Checkout/ }),
    ).toHaveAttribute("aria-current", "page")

    const ranking = await screen.findByRole("list", {
      name: "Elements, most tapped first",
    })
    const rows = within(ranking).getAllByRole("button")
    expect(rows[0]).toHaveTextContent("Pay now")
    expect(rows[0]).toHaveTextContent("66.7%")
    expect(rows[0]).toHaveTextContent("30 rage")
    expect(rows[1]).toHaveTextContent("TextView")
    expect(rows[1]).toHaveTextContent("88 dead")
    expect(
      screen.getByText(/No replay frame of this screen yet/),
    ).toBeInTheDocument()
    expect(
      screen.getByRole("img", {
        name: "Tap density on Checkout: 3 tapped spots",
      }),
    ).toBeInTheDocument()

    const heatmapRequest = requests(fetch)
      .map(({ url }) => url)
      .find(({ pathname }) => pathname.endsWith("/heatmaps"))
    expect(
      Object.fromEntries(heatmapRequest?.searchParams ?? []),
    ).toMatchObject({
      screen: "Checkout",
      kind: "all",
    })
    await expectNoAxeViolations()
  })

  it("switches screens and tap kinds through the URL", async () => {
    installApi(routes)
    const user = userEvent.setup()
    const { router } = renderDashboard("/heatmaps?project=p1&screen=Checkout")
    await screen.findByRole("list", { name: "Elements, most tapped first" })

    await user.click(screen.getByRole("button", { name: /Home/ }))
    await user.click(screen.getByRole("radio", { name: "Rage" }))
    await waitFor(() => {
      expect(searchOf(router)).toMatchObject({ screen: "Home", kind: "rage" })
    })
    expect(
      await screen.findByRole("region", { name: "Heatmap of Home" }),
    ).toBeInTheDocument()

    const pay = screen.getByRole("button", { name: /Pay now/ })
    await user.click(pay)
    expect(pay).toHaveAttribute("aria-pressed", "true")
  })

  it("fetches the replay chunk with the background frame", async () => {
    const fetch = installApi({
      ...routes,
      "GET /projects/p1/heatmaps": {
        ...heatmap,
        frame: {
          session_id: SESSION_ID,
          chunk_index: 0,
          record_index: 2,
          captured_at: "2026-11-28T09:00:00.000Z",
          chunk_url: `/api/v1/projects/p1/replays/${SESSION_ID}/chunks/0`,
        },
      },
      [`GET /projects/p1/replays/${SESSION_ID}/chunks/0`]: () =>
        chunkResponse(0),
    })
    renderDashboard("/heatmaps?project=p1&screen=Checkout")
    expect(
      await screen.findByRole("link", { name: /Background from a session/ }),
    ).toHaveAttribute("href", `/replays/${SESSION_ID}?project=p1`)
    await waitFor(() => {
      expect(
        requests(fetch).some(({ url }) => url.pathname.endsWith("/chunks/0")),
      ).toBe(true)
    })
    await waitFor(() => {
      expect(
        screen.queryByText(/No replay frame of this screen yet/),
      ).not.toBeInTheDocument()
    })
  })

  it("explains an empty range", async () => {
    installApi({
      ...routes,
      "GET /projects/p1/heatmaps/screens": { screens: [] },
    })
    renderDashboard("/heatmaps?project=p1")
    expect(
      await screen.findByText("No taps in this range."),
    ).toBeInTheDocument()
  })
})

describe("heatmap drawing helpers", () => {
  it("sizes the screen from the frame, the viewport or the taps", () => {
    expect(screenSize(heatmap, null)).toEqual({ widthDp: 360, heightDp: 800 })
    expect(screenSize({ ...heatmap, viewport: null }, null)).toEqual({
      widthDp: 344,
      heightDp: 776,
    })
  })

  it("builds an opaque-at-the-top colour ramp", () => {
    const ramp = buildRamp([
      [0, 0, 255],
      [255, 200, 0],
      [255, 0, 0],
    ])
    expect(Array.from(ramp.slice(0, 4))).toEqual([0, 0, 255, 0])
    expect(Array.from(ramp.slice(255 * 4, 256 * 4))).toEqual([255, 0, 0, 210])
  })
})
