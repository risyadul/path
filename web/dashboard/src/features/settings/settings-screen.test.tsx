import { expectNoAxeViolations } from "@/test/a11y"
import { apiError, installApi, me, requests } from "@/test/api"
import { renderDashboard } from "@/test/render"
import { settings } from "@/test/replay-fixtures"
import { screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, describe, expect, it, vi } from "vitest"
import { fromDraft, toDraft } from "./settings-screen"

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

const saved = { ...settings, updated_at: "2026-11-29T05:00:00Z" }

describe("Settings", () => {
  it("turns replay on with a sample rate and a masking rule", async () => {
    const fetch = installApi({
      "GET /me": me,
      "GET /projects/p1/settings": settings,
      "PUT /projects/p1/settings": (_url: URL, init?: RequestInit) => ({
        ...(JSON.parse(
          typeof init?.body === "string" ? init.body : "{}",
        ) as object),
        updated_at: "2026-11-29T05:00:00Z",
      }),
    })
    const user = userEvent.setup()
    renderDashboard("/settings?project=p1")

    await user.click(
      await screen.findByRole("switch", { name: "Record replays" }),
    )
    const sample = screen.getByLabelText("Sessions recorded")
    await user.clear(sample)
    await user.type(sample, "12.5")
    await user.selectOptions(
      screen.getByLabelText("Frames per second, at most"),
      "2",
    )
    const retention = screen.getByLabelText("Keep replays for")
    await user.clear(retention)
    await user.type(retention, "14")
    await user.click(screen.getByRole("button", { name: "Add rule" }))
    await user.type(
      screen.getByRole("textbox", { name: "Rule 1 value" }),
      "promo_banner",
    )
    await user.type(
      screen.getByLabelText("Blocked app versions"),
      "1.0.0\n1.0.0\n1.1.0",
    )
    await expectNoAxeViolations()
    await user.click(screen.getByRole("button", { name: "Save settings" }))

    await waitFor(() => {
      expect(requests(fetch).some(({ method }) => method === "PUT")).toBe(true)
    })
    const put = requests(fetch).find(({ method }) => method === "PUT")
    expect(put?.headers.get("X-Path-CSRF")).toBe("1")
    // Never saved: the ETag is "none".
    expect(put?.headers.get("If-Match")).toBe('"none"')
    expect(put?.body).toEqual({
      replay: {
        enabled: true,
        sample_rate: 0.125,
        max_fps: 2,
        quality_wifi: "medium",
        quality_cellular: "low",
        cellular_allowed: false,
        retention_days: 14,
      },
      masking_rules: [{ match: { path_id: "promo_banner" }, action: "unmask" }],
      blocked_app_versions: ["1.0.0", "1.1.0"],
      kill_switch: false,
    })
    expect(await screen.findByText(/Last saved/)).toBeInTheDocument()
  })

  it("checks values before saving", async () => {
    const fetch = installApi({
      "GET /me": me,
      "GET /projects/p1/settings": saved,
    })
    const user = userEvent.setup()
    renderDashboard("/settings?project=p1")
    const retention = await screen.findByLabelText("Keep replays for")
    await user.clear(retention)
    await user.type(retention, "400")
    await user.click(screen.getByRole("button", { name: "Save settings" }))
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Retention must be a whole number of days from 1 to 365.",
    )
    expect(requests(fetch).some(({ method }) => method === "PUT")).toBe(false)
  })

  it("is read-only for editors and viewers", async () => {
    installApi({
      "GET /me": {
        ...me,
        projects: [
          { id: "p1", name: "Kopi Nusantara · Android", role: "editor" },
        ],
      },
      "GET /projects/p1/settings": saved,
    })
    renderDashboard("/settings?project=p1")
    expect(
      await screen.findByText(/Only project owners and admins can change them/),
    ).toBeInTheDocument()
    expect(
      screen.getByRole("switch", { name: "Record replays" }),
    ).toBeDisabled()
    expect(screen.getByRole("button", { name: "Save settings" })).toBeDisabled()
  })

  it("asks to reload when someone else saved first", async () => {
    let current = saved
    const fetch = installApi({
      "GET /me": me,
      "GET /projects/p1/settings": () => current,
      "PUT /projects/p1/settings": apiError(409, "settings_conflict"),
    })
    const user = userEvent.setup()
    renderDashboard("/settings?project=p1")
    await user.click(
      await screen.findByRole("switch", { name: "Record replays" }),
    )
    await user.click(screen.getByRole("button", { name: "Save settings" }))
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /Someone else saved these settings/,
    )
    const put = requests(fetch).find(({ method }) => method === "PUT")
    expect(put?.headers.get("If-Match")).toBe('"2026-11-29T05:00:00Z"')

    current = {
      ...saved,
      kill_switch: true,
      updated_at: "2026-11-29T06:00:00Z",
    }
    await user.click(screen.getByRole("button", { name: "Reload settings" }))
    expect(
      await screen.findByRole("switch", { name: "Kill switch" }),
    ).toBeChecked()
    expect(screen.queryByRole("alert")).not.toBeInTheDocument()
  })

  it("reports a refused save", async () => {
    installApi({
      "GET /me": me,
      "GET /projects/p1/settings": saved,
      "PUT /projects/p1/settings": apiError(403, "forbidden"),
    })
    const user = userEvent.setup()
    renderDashboard("/settings?project=p1")
    await user.click(
      await screen.findByRole("button", { name: "Save settings" }),
    )
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Only project owners and admins can change settings.",
    )
  })
})

describe("settings draft", () => {
  it("keeps extra criteria of a rule so saving never widens it", () => {
    const draft = toDraft({
      ...saved,
      masking_rules: [
        { match: { selector: "A>B", class: "ImageView" }, action: "unmask" },
      ],
    })
    expect(draft.rules[0]).toMatchObject({
      key: "selector",
      value: "A>B",
      others: { class: "ImageView" },
    })
    const body = fromDraft(draft)
    expect(typeof body === "object" && body.masking_rules).toEqual([
      { match: { class: "ImageView", selector: "A>B" }, action: "unmask" },
    ])
  })

  it("rejects an empty rule and a sample rate above 100%", () => {
    const draft = toDraft(saved)
    expect(fromDraft({ ...draft, samplePercent: "101" })).toMatch(/Sample rate/)
    expect(
      fromDraft({
        ...draft,
        rules: [{ key: "path_id", value: " ", action: "mask", others: {} }],
      }),
    ).toMatch(/masking rule/)
  })
})
