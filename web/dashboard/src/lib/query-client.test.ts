import { describe, expect, it, vi } from "vitest"
import { ApiError } from "./api"
import { createDashboardQueryClient } from "./query-client"

const cause = new Error("Request failed")

describe("dashboard query retries", () => {
  it.each([
    new ApiError("Network error", { kind: "network", cause }),
    new ApiError("HTTP 500", { kind: "http", status: 500, body: undefined }),
    new ApiError("HTTP 599", { kind: "http", status: 599, body: undefined }),
  ])("retries %s twice", async (error) => {
    const client = createDashboardQueryClient()
    const queryFn = vi.fn().mockRejectedValue(error)

    await expect(
      client.query({ queryKey: ["dashboard"], queryFn, retryDelay: 0 }),
    ).rejects.toBe(error)
    expect(queryFn).toHaveBeenCalledTimes(3)
  })

  it.each([
    new ApiError("HTTP 404", { kind: "http", status: 404, body: undefined }),
    new ApiError("HTTP 429", { kind: "http", status: 429, body: undefined }),
    new ApiError("Decode error", { kind: "decode", cause }),
    new ApiError("Abort", { kind: "aborted", cause }),
    new ApiError("Timeout", { kind: "timeout", cause }),
    new ApiError("Configuration error", { kind: "configuration", cause }),
    cause,
  ])("does not retry %s", async (error) => {
    const client = createDashboardQueryClient()
    const queryFn = vi.fn().mockRejectedValue(error)

    await expect(
      client.query({ queryKey: ["dashboard"], queryFn, retryDelay: 0 }),
    ).rejects.toBe(error)
    expect(queryFn).toHaveBeenCalledOnce()
  })
})
