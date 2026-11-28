import { buildFunnelRequest } from "@/features/funnels/request"
import { validateFunnelsSearch } from "@/features/funnels/funnels-search"
import { buildInsightsRequest } from "@/features/insights/request"
import { validateInsightsSearch } from "@/features/insights/insights-search"
import { eventOptions } from "@/features/pickers/event-picker"
import { withRef } from "@/features/pickers/event-ref"
import { buildRetentionRequest } from "@/features/retention/request"
import { validateRetentionSearch } from "@/features/retention/retention-search"
import { makeEvent } from "@/test/api"
import { describe, expect, it } from "vitest"
import { validateDataSearch } from "./data-search"
import {
  changeField,
  isComplete,
  nameFromEvent,
  ruleFromEvent,
  ruleSummary,
  suggestSelector,
} from "./rule"

const ID = "77777777-7777-4777-8777-000000000001"

describe("selector suggestions", () => {
  it("keeps the class and entry of the tapped element", () => {
    expect(
      suggestSelector("[root]>LinearLayout:eq(0)>CardView:eq(2)#cvPickup"),
    ).toBe("CardView#cvPickup")
    expect(suggestSelector("[root]>Compose:Button:eq(1)#pay")).toBe(
      "Compose:Button#pay",
    )
  })

  it("falls back to the full path, or the known suffix of a cut selector", () => {
    expect(suggestSelector("[root]>LinearLayout:eq(0)>Button:eq(2)")).toBe(
      "[root]>LinearLayout:eq(0)>Button:eq(2)",
    )
    expect(suggestSelector("…>FrameLayout:eq(3)>Button:eq(2)")).toBe(
      "FrameLayout:eq(3)>Button:eq(2)",
    )
  })
})

describe("rules from a tap", () => {
  const tap = makeEvent({
    event: "$tap",
    type: "autocapture",
    screen: { name: "Home", seq: 1, previous: null },
    element: {
      selector: "[root]>LinearLayout:eq(0)>CardView:eq(2)#cvPickup",
      path_id: null,
      interaction: "tap",
      target: { class: "CardView", res_id: "cvPickup", text: "Book pickup" },
      x_dp: 1,
      y_dp: 2,
    },
  })

  it("matches the gesture, screen and selector", () => {
    expect(ruleFromEvent(tap)).toEqual({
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
    })
    expect(nameFromEvent(tap)).toBe("Tap · Book pickup · Home")
  })

  it("prefers the stable ID when the app set one", () => {
    const withId = makeEvent({
      ...tap,
      element: tap.element ? { ...tap.element, path_id: "home.pickup" } : null,
    })
    expect(ruleFromEvent(withId).conditions.at(-1)).toEqual({
      field: "element_path_id",
      op: "eq",
      value: "home.pickup",
    })
  })
})

describe("rule helpers", () => {
  it("keeps an operator only where it applies", () => {
    const selector = {
      field: "element_selector",
      op: "matches_selector",
      value: "A",
    } as const
    expect(changeField(selector, "screen_name").op).toBe("eq")
    expect(
      changeField({ field: "screen_name", op: "contains", value: "x" }, "event")
        .op,
    ).toBe("contains")
    expect(changeField({ ...selector, op: "eq" }, "element_selector").op).toBe(
      "eq",
    )
  })

  it("summarises and checks completeness", () => {
    const rule = {
      version: 1,
      match: "any",
      conditions: [
        { field: "screen_name", op: "eq", value: "Home" },
        { field: "element_target_text", op: "contains", value: " " },
      ],
    } as const
    expect(ruleSummary({ ...rule, conditions: [...rule.conditions] })).toBe(
      "screen = Home or element text ∋  ",
    )
    expect(isComplete({ ...rule, conditions: [...rule.conditions] })).toBe(
      false,
    )
  })
})

describe("defined events in queries", () => {
  it("reads defined events from the URL and sends defined_event_id", () => {
    const insights = validateInsightsSearch({
      series: [
        { defined: ID.toUpperCase(), measure: "uniques" },
        { event: "Order Created" },
        { event: "both", defined: ID },
        { defined: "not-a-uuid" },
      ],
    })
    expect(insights.series).toEqual([
      { defined: ID, measure: "uniques" },
      { event: "Order Created", measure: "total" },
    ])
    expect(buildInsightsRequest(insights, "2026-11-29")?.series).toEqual([
      { defined_event_id: ID, measure: "uniques", filters: [] },
      { event: "Order Created", measure: "total", filters: [] },
    ])

    const funnels = validateFunnelsSearch({
      steps: [{ event: "App Opened" }, { defined: ID }],
    })
    expect(buildFunnelRequest(funnels, "2026-11-29")?.steps).toEqual([
      { event: "App Opened", filters: [] },
      { defined_event_id: ID, filters: [] },
    ])

    const retention = validateRetentionSearch({
      start: { defined: ID },
      return: "Order Created",
    })
    const body = buildRetentionRequest(retention, "2026-11-29")
    expect(body?.start_event).toEqual({ defined_event_id: ID })
    expect(body?.return_event).toBe("Order Created")
  })

  it("replaces the reference without keeping the old one", () => {
    expect(
      withRef({ event: "a", measure: "total" as const }, { defined: ID }),
    ).toEqual({ defined: ID, measure: "total" })
  })

  it("lists defined events first in the picker", () => {
    const options = eventOptions([
      { event: "Order Created", type: "track", kind: "event", count_30d: 9 },
      {
        event: "Pickup tapped",
        type: "defined",
        kind: "defined",
        defined_event_id: ID,
        count_30d: 4,
      },
    ])
    expect(options.map((o) => [o.group, o.label, o.value])).toEqual([
      ["Defined events", "Pickup tapped", { defined: ID }],
      ["Tracked events", "Order Created", { event: "Order Created" }],
    ])
  })
})

describe("Data URL state", () => {
  it("opens one drawer at a time and drops broken drafts", () => {
    const draft = {
      rule: {
        version: 1,
        match: "all",
        conditions: [{ field: "event", op: "eq", value: "$tap" }],
      },
    }
    expect(validateDataSearch({ draft }).draft?.rule.conditions).toHaveLength(1)
    expect(validateDataSearch({ draft, edit: ID }).draft).toBeUndefined()
    expect(
      validateDataSearch({
        draft: { rule: { version: 2, match: "all", conditions: [] } },
      }).draft,
    ).toBeUndefined()
    expect(
      validateDataSearch({
        draft: {
          rule: {
            version: 1,
            match: "all",
            conditions: [{ field: "sql", op: "eq", value: "x" }],
          },
        },
      }).draft,
    ).toBeUndefined()
  })
})
