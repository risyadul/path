import { describe, expect, it } from "vitest"
import { formatTypes, parseTypes, validateLiveSearch } from "./live-search"

describe("Live URL filters", () => {
  it("reads event types from a comma list and ignores unknown ones", () => {
    expect(parseTypes("network_error,track,pageview,track")).toEqual([
      "track",
      "network_error",
    ])
    expect(parseTypes(undefined)).toEqual([])
  })

  it("writes types in a stable order and drops an empty list", () => {
    expect(formatTypes(["screen", "track"])).toBe("track,screen")
    expect(formatTypes([])).toBeUndefined()
  })

  it("normalises incoming search params", () => {
    expect(validateLiveSearch({ q: "order", type: "screen,bogus" })).toEqual({
      q: "order",
      type: "screen",
    })
    expect(validateLiveSearch({ q: "  ", type: "bogus", extra: 1 })).toEqual({
      q: undefined,
      type: undefined,
    })
    expect(validateLiveSearch({ q: 42 })).toEqual({
      q: undefined,
      type: undefined,
    })
    expect(validateLiveSearch({ q: "x".repeat(400) }).q).toHaveLength(255)
  })
})
