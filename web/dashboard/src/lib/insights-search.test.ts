import { describe, expect, it } from "vitest"
import { insightsSearch } from "./insights-search"

describe("Insights search parameters", () => {
  it("parses an inclusive ISO date range and granularity", () => {
    expect(
      insightsSearch.parse({
        from: "2026-11-01",
        to: "2026-11-28",
        granularity: "week",
        unrelated: true,
      }),
    ).toEqual({ from: "2026-11-01", to: "2026-11-28", granularity: "week" })
  })

  it("accepts a range containing a single day", () => {
    expect(
      insightsSearch.parse({ from: "2026-11-28", to: "2026-11-28" }),
    ).toEqual({
      from: "2026-11-28",
      to: "2026-11-28",
      granularity: "day",
    })
  })

  it.each([
    {},
    { from: "2026-11-01" },
    { to: "2026-11-28" },
    { from: "2026-02-30", to: "2026-03-01" },
    { from: "2026-11-28", to: "2026-11-01" },
    { from: 20261101, to: "2026-11-28", granularity: "year" },
  ])("uses the default for incomplete or invalid search %j", (search) => {
    expect(insightsSearch.parse(search)).toEqual({ granularity: "day" })
  })
})
