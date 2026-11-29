import { validateFunnelsSearch } from "@/features/funnels/funnels-search"
import { validateInsightsSearch } from "@/features/insights/insights-search"
import { validateRetentionSearch } from "@/features/retention/retention-search"
import { validateUsersSearch } from "@/features/users/users-search"
import {
  defaultParseSearch,
  defaultStringifySearch,
} from "@tanstack/react-router"
import { describe, expect, it } from "vitest"
import { reportQueryOf } from "./query-search"

/** Writes search to a URL query string and reads it back, like the router does. */
const throughUrl = (search: Record<string, unknown>) =>
  defaultParseSearch(defaultStringifySearch(search))

const compact = (search: object) =>
  Object.fromEntries(Object.entries(search).filter(([, v]) => v !== undefined))

describe("shared query URL state", () => {
  it("keeps names up to 255 and filter values up to 1024 characters, like the API", () => {
    const name = "e".repeat(255)
    const value = "v".repeat(1024)
    const search = validateInsightsSearch(
      throughUrl({
        series: [{ event: name, measure: "total" }],
        filters: [
          { kind: "property", key: "k".repeat(255), op: "eq", value },
          { kind: "property", key: "k".repeat(256), op: "eq", value: "x" },
          { kind: "property", key: "long", op: "eq", value: `${value}v` },
        ],
      }),
    )
    expect(search.series?.[0]).toMatchObject({ event: name })
    expect(search.filters).toEqual([
      { kind: "property", key: "k".repeat(255), op: "eq", value },
    ])
  })

  it("round-trips a full Insights query through the URL", () => {
    const search = {
      range: "7d",
      granularity: "hour",
      compare: true,
      filters: [
        { kind: "context", key: "app_version", op: "eq", value: "2.14.0" },
        { kind: "property", key: "coupon", op: "set" },
      ],
      series: [
        { event: "Order Created", measure: "uniques" },
        {
          event: "Cart Viewed",
          measure: "total",
          filters: [{ kind: "property", key: "items", op: "neq", value: "0" }],
        },
      ],
      breakdown: { kind: "context", key: "os_name" },
      chart: "bar",
      report: "r1",
    }
    const parsed = validateInsightsSearch(throughUrl(search))
    expect(compact(parsed)).toEqual(search)
    // Parsing is stable: validating the validated value changes nothing.
    expect(compact(validateInsightsSearch(throughUrl(parsed)))).toEqual(search)
  })

  it("leaves defaults out of the URL", () => {
    expect(
      compact(
        validateInsightsSearch({
          range: "30d",
          granularity: "day",
          compare: false,
          chart: "line",
          filters: [],
          series: [],
        }),
      ),
    ).toEqual({})
  })

  it("prefers a complete custom range over a preset and drops a broken one", () => {
    expect(
      compact(
        validateInsightsSearch({
          range: "7d",
          from: "2026-11-01",
          to: "2026-11-10",
        }),
      ),
    ).toEqual({ from: "2026-11-01", to: "2026-11-10" })
    expect(
      compact(
        validateInsightsSearch({
          range: "7d",
          from: "2026-11-10",
          to: "2026-11-01",
        }),
      ),
    ).toEqual({ range: "7d" })
    expect(
      compact(validateInsightsSearch({ from: "2026-02-30", to: "2026-03-01" })),
    ).toEqual({})
  })

  it("keeps valid list items, drops invalid ones and caps the count", () => {
    const parsed = validateInsightsSearch({
      series: [
        { event: "A" },
        { event: "" },
        { measure: "total" },
        "not an object",
        { event: "B", measure: "sum" },
        { event: "C" },
        { event: "D" },
        { event: "E" },
        { event: "F" },
      ],
      filters: [
        { kind: "context", key: "locale", op: "eq" },
        { kind: "nope", key: "x", op: "eq", value: "1" },
        { kind: "property", key: "plan", op: "like", value: "pro" },
      ],
    })
    expect(
      parsed.series?.map((item) => ("event" in item ? item.event : null)),
    ).toEqual(["A", "B", "C", "D", "E"])
    expect(parsed.series?.[1]?.measure).toBe("total")
    // A missing value is an empty match, not a dropped filter.
    expect(parsed.filters).toEqual([
      { kind: "context", key: "locale", op: "eq", value: "" },
    ])
  })

  it("falls back to defaults for values of the wrong type", () => {
    expect(
      compact(
        validateInsightsSearch({
          range: "2y",
          granularity: "month",
          compare: "yes",
          chart: "pie",
          breakdown: { kind: "property" },
          series: "Order Created",
        }),
      ),
    ).toEqual({})
  })

  it("validates Funnels: steps, window and no time-series controls", () => {
    const search = {
      steps: [{ event: "Cart Viewed" }, { event: "Order Created" }],
      window: 3_600,
      breakdown: { kind: "property", key: "plan" },
      filters: [
        { kind: "context", key: "os_name", op: "eq", value: "Android" },
      ],
    }
    expect(compact(validateFunnelsSearch(throughUrl(search)))).toEqual(search)
    expect(
      compact(
        validateFunnelsSearch({
          ...search,
          window: 86_400,
          granularity: "week",
          compare: true,
        }),
      ),
    ).toEqual({ ...search, window: undefined })
    expect(validateFunnelsSearch({ window: 5 }).window).toBeUndefined()
    expect(validateFunnelsSearch({ window: 1.5 }).window).toBeUndefined()
    expect(
      validateFunnelsSearch({
        steps: Array.from({ length: 12 }, (_, i) => ({
          event: `S${String(i)}`,
        })),
      }).steps,
    ).toHaveLength(10)
  })

  it("validates Retention: events, bucket and column count", () => {
    const search = {
      start: "Signed Up",
      return: "Order Created",
      period: "week",
      periods: 13,
    }
    expect(compact(validateRetentionSearch(throughUrl(search)))).toEqual(search)
    // The default column count for the bucket is left out.
    expect(
      compact(validateRetentionSearch({ period: "day", periods: 8 })),
    ).toEqual({})
    expect(validateRetentionSearch({ periods: 99 }).periods).toBeUndefined()
  })

  it("validates the Users search", () => {
    expect(validateUsersSearch({ q: "  u_40  " })).toEqual({ q: "u_40" })
    expect(validateUsersSearch({ q: "   " })).toEqual({ q: undefined })
    expect(validateUsersSearch({ q: 42 })).toEqual({ q: undefined })
  })

  it("stores everything but the project and the open report in a saved query", () => {
    expect(
      reportQueryOf({
        project: "p1",
        report: "r1",
        range: "7d",
        series: [{ event: "A" }],
        chart: undefined,
      }),
    ).toEqual({ range: "7d", series: [{ event: "A" }] })
  })
})
