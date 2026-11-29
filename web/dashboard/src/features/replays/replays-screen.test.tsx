import { expectNoAxeViolations } from "@/test/a11y"
import { apiError, installApi, me, requests } from "@/test/api"
import { renderDashboard, searchOf } from "@/test/render"
import {
  chunkResponse,
  manifest,
  replaySummary,
  SESSION_ID,
  settings,
  T0,
} from "@/test/replay-fixtures"
import { act, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, describe, expect, it, vi } from "vitest"

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

const replayRoutes = {
  "GET /me": me,
  "GET /projects/p1/settings": {
    ...settings,
    replay: { ...settings.replay, enabled: true },
  },
  "GET /projects/p1/replays": { replays: [replaySummary], next_cursor: null },
  [`GET /projects/p1/replays/${SESSION_ID}`]: manifest,
  [`GET /projects/p1/replays/${SESSION_ID}/chunks/0`]: () => chunkResponse(0),
  [`GET /projects/p1/replays/${SESSION_ID}/chunks/1`]: () => chunkResponse(1),
}

describe("Replays list", () => {
  it("lists sessions with their person, screens and length", async () => {
    const fetch = installApi(replayRoutes)
    renderDashboard(
      "/replays?project=p1&range=30d&person=5A2B7C1E-1111-4222-8333-944455556666",
    )

    const list = await screen.findByRole("list", {
      name: "Sessions, newest first",
    })
    const link = within(list).getByRole("link")
    expect(link).toHaveTextContent("u_40210")
    expect(link).toHaveTextContent("Home → Payment")
    expect(link).toHaveTextContent("0:30")
    expect(link).toHaveTextContent("hidden screens")
    expect(link).toHaveAttribute("href", `/replays/${SESSION_ID}?project=p1`)

    const query = requests(fetch)
      .map(({ url }) => url)
      .find(({ pathname }) => pathname.endsWith("/replays"))
    expect(query?.searchParams.get("person_id")).toBe(
      "5a2b7c1e-1111-4222-8333-944455556666",
    )
    expect(query?.searchParams.get("limit")).toBe("50")
    expect(screen.queryByText(/Replay is off/)).not.toBeInTheDocument()
    await expectNoAxeViolations()
  })

  it("changes the range and clears the person filter through the URL", async () => {
    installApi(replayRoutes)
    const user = userEvent.setup()
    const { router } = renderDashboard(
      "/replays?project=p1&person=5a2b7c1e-1111-4222-8333-944455556666",
    )
    await screen.findByRole("list", { name: "Sessions, newest first" })

    await user.click(screen.getByRole("radio", { name: "Last 30 days" }))
    await waitFor(() => {
      expect(searchOf(router).range).toBe("30d")
    })
    await user.click(
      screen.getByRole("button", { name: "Show every person's sessions" }),
    )
    await waitFor(() => {
      expect(searchOf(router).person).toBeUndefined()
    })
  })

  it("says when replay is off and nothing was recorded", async () => {
    installApi({
      ...replayRoutes,
      "GET /projects/p1/settings": settings,
      "GET /projects/p1/replays": { replays: [], next_cursor: null },
    })
    renderDashboard("/replays?project=p1")
    expect(
      await screen.findByText("Replay is off for this project."),
    ).toBeInTheDocument()
    expect(
      screen.getByText("No recorded sessions in this range."),
    ).toBeInTheDocument()
    expect(screen.getByRole("link", { name: "Open settings" })).toHaveAttribute(
      "href",
      "/settings?project=p1",
    )
  })
})

describe("Replay player", () => {
  it("loads every chunk, shows the screen and follows the event list", async () => {
    installApi(replayRoutes)
    const user = userEvent.setup()
    renderDashboard(`/replays/${SESSION_ID}?project=p1`)

    expect(
      await screen.findByRole("heading", { name: /Session/ }),
    ).toHaveTextContent("00000001")
    await screen.findByText("1 frame")
    expect(screen.getByRole("figure")).toHaveTextContent("Home")
    expect(screen.getByRole("link", { name: /u_40210/ })).toHaveAttribute(
      "href",
      `/users/${replaySummary.person_id}?project=p1`,
    )

    // Choosing an event seeks there: the Payment screen is a secure window.
    const events = screen.getByRole("region", { name: "Events" })
    await user.click(
      within(events).getByRole("button", { name: /Payment Started/ }),
    )
    expect(
      within(events).getByRole("button", { name: /Payment Started/ }),
    ).toHaveAttribute("aria-current", "true")
    expect(screen.getByRole("figure")).toHaveTextContent("Payment")
    expect(
      screen.getByText(/Hidden screen: the app marked this window as private/),
    ).toBeInTheDocument()
    expect(
      screen.getByRole("slider", { name: "Playback position" }),
    ).toHaveAttribute("aria-valuetext", "0:23 of 0:30")

    await user.click(within(events).getByRole("radio", { name: "Taps" }))
    expect(within(events).getAllByRole("button")).toHaveLength(1)
    expect(within(events).getByText("rage")).toBeInTheDocument()
    await expectNoAxeViolations()
  })

  it("plays and seeks from the keyboard", async () => {
    installApi(replayRoutes)
    const user = userEvent.setup()
    renderDashboard(`/replays/${SESSION_ID}?project=p1&at=${String(T0 + 1000)}`)
    const slider = await screen.findByRole("slider", {
      name: "Playback position",
    })
    expect(slider).toHaveAttribute("aria-valuetext", "0:01 of 0:30")

    await user.keyboard("{ArrowRight}")
    expect(slider).toHaveAttribute("aria-valuetext", "0:11 of 0:30")
    await user.keyboard("{ArrowLeft}{ArrowLeft}")
    expect(slider).toHaveAttribute("aria-valuetext", "0:00 of 0:30")

    expect(screen.getByRole("button", { name: "Play" })).toBeInTheDocument()
    await user.keyboard(" ")
    expect(screen.getByRole("button", { name: "Pause" })).toBeInTheDocument()
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 120))
    })
    await user.keyboard(" ")
    expect(screen.getByRole("button", { name: "Play" })).toBeInTheDocument()
    await user.keyboard(">")
    expect(
      screen.getByRole("radio", { name: "2 times speed" }),
    ).toHaveAttribute("aria-checked", "true")
  })

  it("explains a session without a replay", async () => {
    installApi({
      ...replayRoutes,
      [`GET /projects/p1/replays/${SESSION_ID}`]: apiError(404, "not_found"),
    })
    renderDashboard(`/replays/${SESSION_ID}?project=p1`)
    expect(
      await screen.findByRole("heading", {
        name: "No replay for this session",
      }),
    ).toBeInTheDocument()
  })
})
