import { buildFunnelRequest } from "@/features/funnels/request"
import { buildInsightsRequest } from "@/features/insights/request"
import { buildRetentionRequest } from "@/features/retention/request"
import { personsSearchParams } from "@/lib/api/persons"
import { describe, expect, it } from "vitest"

const today = "2026-11-29"
const android = {
  kind: "context",
  key: "os_name",
  op: "eq",
  value: "Android",
} as const

describe("request building", () => {
  it("builds the Insights body from URL state", () => {
    expect(
      buildInsightsRequest(
        {
          range: "7d",
          granularity: "hour",
          compare: true,
          filters: [android],
          series: [
            { event: "Order Created", measure: "uniques" },
            {
              event: "Cart Viewed",
              measure: "total",
              filters: [{ kind: "property", key: "items", op: "set" }],
            },
          ],
          breakdown: { kind: "property", key: "plan" },
          report: "r1",
        },
        today,
      ),
    ).toEqual({
      date_from: "2026-11-23",
      date_to: "2026-11-29",
      granularity: "hour",
      series: [
        { event: "Order Created", measure: "uniques", filters: [] },
        {
          event: "Cart Viewed",
          measure: "total",
          filters: [{ kind: "property", key: "items", op: "set" }],
        },
      ],
      breakdown: { kind: "property", key: "plan" },
      filters: [android],
      compare: true,
    })
  })

  it("uses defaults and waits for a series", () => {
    expect(buildInsightsRequest({}, today)).toBeNull()
    expect(
      buildInsightsRequest(
        { series: [{ event: "A", measure: "total" }], granularity: "hour" },
        today,
      ),
    ).toMatchObject({
      date_from: "2026-10-31",
      date_to: today,
      granularity: "day",
      breakdown: null,
      filters: [],
      compare: false,
    })
  })

  it("builds the Funnels body and needs two steps", () => {
    expect(buildFunnelRequest({ steps: [{ event: "A" }] }, today)).toBeNull()
    expect(
      buildFunnelRequest(
        {
          from: "2026-11-01",
          to: "2026-11-10",
          steps: [
            { event: "Cart Viewed", filters: [android] },
            { event: "Order Created" },
          ],
          window: 3_600,
          breakdown: { kind: "context", key: "app_version" },
        },
        today,
      ),
    ).toEqual({
      date_from: "2026-11-01",
      date_to: "2026-11-10",
      steps: [
        { event: "Cart Viewed", filters: [android] },
        { event: "Order Created", filters: [] },
      ],
      window_seconds: 3_600,
      breakdown: { kind: "context", key: "app_version" },
      filters: [],
    })
    expect(
      buildFunnelRequest({ steps: [{ event: "A" }, { event: "B" }] }, today)
        ?.window_seconds,
    ).toBe(86_400)
  })

  it("builds the Retention body and needs both events", () => {
    expect(buildRetentionRequest({ start: "Signed Up" }, today)).toBeNull()
    expect(
      buildRetentionRequest(
        {
          start: "Signed Up",
          return: "Order Created",
          period: "week",
          filters: [android],
        },
        today,
      ),
    ).toEqual({
      date_from: "2026-10-31",
      date_to: today,
      start_event: "Signed Up",
      return_event: "Order Created",
      period: "week",
      periods: 8,
      filters: [android],
    })
    expect(
      buildRetentionRequest({ start: "A", return: "A", periods: 31 }, today)
        ?.periods,
    ).toBe(31)
  })

  it("builds the person list query", () => {
    expect(personsSearchParams({}).toString()).toBe("limit=50")
    expect(
      personsSearchParams({ search: " u_4 ", cursor: "c2" }).toString(),
    ).toBe("limit=50&search=u_4&cursor=c2")
  })
})
