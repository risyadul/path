import { expectNoAxeViolations } from "@/test/a11y"
import { apiError, installApi, me, urlOf } from "@/test/api"
import { renderDashboard, searchOf } from "@/test/render"
import { screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { safeRedirect } from "./redirect"

beforeEach(() => {
  vi.spyOn(window, "scrollTo").mockImplementation(() => undefined)
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

async function fillIn(email: string, password: string) {
  const user = userEvent.setup()
  await screen.findByRole("heading", { name: "Sign in" })
  if (email) await user.type(screen.getByLabelText("Email"), email)
  if (password) await user.type(screen.getByLabelText("Password"), password)
  await user.click(screen.getByRole("button", { name: "Sign in" }))
  return user
}

describe("sign-in", () => {
  it("asks for both fields before sending anything", async () => {
    const fetch = installApi({ "GET /me": apiError(401, "unauthorized") })
    renderDashboard("/login")
    await fillIn("", "")

    expect(screen.getByRole("alert")).toHaveTextContent(
      "Enter your email and password.",
    )
    expect(screen.getByLabelText("Email")).toHaveFocus()
    expect(screen.getByLabelText("Email")).toHaveAttribute(
      "aria-invalid",
      "true",
    )
    expect(fetch.mock.calls.some(([, init]) => init?.method === "POST")).toBe(
      false,
    )
  })

  it("explains wrong credentials and lets the user retry the password", async () => {
    installApi({
      "GET /me": apiError(401, "unauthorized"),
      "POST /auth/login": apiError(401, "invalid_credentials"),
    })
    renderDashboard("/login")
    await fillIn("owner@example.com", "wrong")

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "The email or password is incorrect.",
    )
    const password = screen.getByLabelText("Password")
    expect(password).toHaveValue("")
    expect(password).toHaveFocus()
    expect(password).toHaveAttribute("aria-invalid", "true")
    expect(password).toHaveAccessibleDescription(
      "The email or password is incorrect.",
    )
  })

  it("explains rate limiting", async () => {
    installApi({
      "GET /me": apiError(401, "unauthorized"),
      "POST /auth/login": apiError(429, "rate_limited"),
    })
    renderDashboard("/login")
    await fillIn("owner@example.com", "secret")

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Too many sign-in attempts. Wait a minute, then try again.",
    )
  })

  it("explains when the server cannot be reached", async () => {
    installApi({ "GET /me": apiError(401, "unauthorized") })
    renderDashboard("/login")
    await screen.findByRole("heading", { name: "Sign in" })
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("offline")))
    await fillIn("owner@example.com", "secret")

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Can't reach Path. Check your connection and try again.",
    )
  })

  it("signs in with a CSRF-marked request and returns to the requested page", async () => {
    let signedIn = false
    const fetch = installApi({
      "GET /me": () => (signedIn ? me : apiError(401, "unauthorized")),
      "POST /auth/login": () => {
        signedIn = true
        return null
      },
    })
    const { router } = renderDashboard(
      "/login?redirect=%2Finsights%3Fproject%3Dp2",
    )
    await fillIn("owner@example.com", "secret")

    await screen.findByRole("heading", { name: "Insights" })
    expect(router.state.location.pathname).toBe("/insights")
    expect(searchOf(router)).toMatchObject({ project: "p2" })

    const login = fetch.mock.calls.find(([, init]) => init?.method === "POST")
    expect(urlOf(login?.[0]).pathname).toBe("/api/v1/auth/login")
    expect(new Headers(login?.[1]?.headers).get("X-Path-CSRF")).toBe("1")
    expect(
      JSON.parse(typeof login?.[1]?.body === "string" ? login[1].body : ""),
    ).toEqual({
      email: "owner@example.com",
      password: "secret",
    })
  })

  it("skips the form when already signed in", async () => {
    installApi({
      "GET /me": me,
      "GET /projects/:project/events/live": { events: [], next_cursor: null },
    })
    const { router } = renderDashboard("/login?redirect=//evil.example")

    await screen.findByRole("heading", { name: "Live events" })
    await waitFor(() => {
      expect(router.state.location.pathname).toBe("/live")
    })
  })

  it("has no detectable accessibility problems", async () => {
    installApi({
      "GET /me": apiError(401, "unauthorized"),
      "POST /auth/login": apiError(401, "invalid_credentials"),
    })
    renderDashboard("/login")
    await fillIn("owner@example.com", "wrong")
    await screen.findByRole("alert")
    await expectNoAxeViolations()
  })
})

describe("safeRedirect", () => {
  it.each([
    ["/live?project=p1", "/live?project=p1"],
    ["//evil.example", undefined],
    ["/\\evil.example", undefined],
    ["https://evil.example", undefined],
    ["/login", undefined],
    [42, undefined],
  ])("treats %s as %s", (input, expected) => {
    expect(safeRedirect(input)).toBe(expected)
  })
})
