import { afterEach, describe, expect, it, vi } from "vitest"
import { z } from "zod"
import {
  apiErrorCode,
  ApiError,
  apiRequest,
  isApiErrorStatus,
  setUnauthorizedHandler,
} from "./index"

const user = z.object({ id: z.string() })
const emptyResponse = z.undefined()

const decode = (body: unknown) => user.parse(body)

afterEach(() => {
  setUnauthorizedHandler(undefined)
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe("apiRequest", () => {
  it("joins a configured base URL, passes request options, and decodes JSON", async () => {
    const fetch = vi
      .fn<typeof globalThis.fetch>()
      .mockResolvedValue(Response.json({ id: "1" }))
    const { signal } = new AbortController()
    const timeout = vi.spyOn(AbortSignal, "timeout")
    vi.stubEnv("VITE_API_BASE_URL", "https://path.example/api/")
    vi.stubGlobal("fetch", fetch)

    await expect(
      apiRequest("/users?limit=1", {
        decode,
        method: "GET",
        headers: { "X-Path-Test": "yes" },
        signal,
      }),
    ).resolves.toEqual({ id: "1" })

    const [url, init] = fetch.mock.calls[0] ?? []
    expect(url).toEqual(new URL("https://path.example/api/users?limit=1"))
    expect(init?.method).toBe("GET")
    expect(timeout).toHaveBeenCalledWith(30_000)
    expect(init?.signal).toBeInstanceOf(AbortSignal)
    expect(new Headers(init?.headers).get("Accept")).toBe("application/json")
    expect(new Headers(init?.headers).get("X-Path-Test")).toBe("yes")
  })

  it("defaults to /api/v1 on the dashboard origin and permits empty responses", async () => {
    const fetch = vi
      .fn<typeof globalThis.fetch>()
      .mockResolvedValue(new Response(null, { status: 204 }))
    vi.stubEnv("VITE_API_BASE_URL", undefined)
    vi.stubGlobal("fetch", fetch)

    await expect(
      apiRequest("/health", {
        decode: (body) => {
          emptyResponse.parse(body)
        },
      }),
    ).resolves.toBeUndefined()
    expect(fetch.mock.calls[0]?.[0]).toEqual(
      new URL("/api/v1/health", window.location.origin),
    )
  })

  it("keeps HTTP status and structured error body available to callers", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValue(
          Response.json({ error: "missing" }, { status: 404 }),
        ),
    )

    const request = apiRequest("/users/unknown", { decode })
    await expect(request).rejects.toBeInstanceOf(ApiError)
    await expect(request).rejects.toMatchObject({
      details: { kind: "http", status: 404, body: { error: "missing" } },
    })
  })

  it("preserves a non-JSON HTTP error body", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(new Response("Unavailable", { status: 503 })),
    )

    await expect(apiRequest("/users", { decode })).rejects.toMatchObject({
      details: { kind: "http", status: 503, body: "Unavailable" },
    })
  })

  it.each(["{", '{"id": 10}'])(
    "reports an invalid success payload %s",
    async (body) => {
      vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(body)))

      await expect(apiRequest("/users/1", { decode })).rejects.toMatchObject({
        details: { kind: "decode" },
      })
    },
  )

  it("reports transport errors with their cause", async () => {
    const cause = new TypeError("Failed to fetch")
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(cause))

    await expect(apiRequest("/users", { decode })).rejects.toMatchObject({
      details: { kind: "network", cause },
    })
  })

  it("recognizes cancellation during fetch and while reading the body", async () => {
    const controller = new AbortController()
    const cause = new DOMException("Aborted", "AbortError")
    const fetch = vi.fn<typeof globalThis.fetch>().mockRejectedValueOnce(cause)
    const response = new Response()
    vi.spyOn(response, "text").mockImplementation(() => {
      controller.abort(cause)
      return Promise.reject(cause)
    })
    fetch.mockResolvedValueOnce(response)
    vi.stubGlobal("fetch", fetch)

    for (const signal of [undefined, controller.signal]) {
      await expect(
        apiRequest("/users", { decode, signal }),
      ).rejects.toMatchObject({
        details: { kind: "aborted", cause },
      })
    }
  })

  it("times out while reading a response with an active caller signal", async () => {
    const controller = new AbortController()
    const response = new Response()
    const cause = new DOMException(
      "The response body was interrupted",
      "AbortError",
    )
    const fetch = vi.fn<typeof globalThis.fetch>().mockResolvedValue(response)
    vi.spyOn(response, "text").mockImplementation(
      () =>
        new Promise((_, reject) => {
          const signal = fetch.mock.calls[0]?.[1]?.signal
          signal?.addEventListener(
            "abort",
            () => {
              reject(cause)
            },
            { once: true },
          )
        }),
    )
    vi.stubGlobal("fetch", fetch)

    await expect(
      apiRequest("/users", {
        decode,
        signal: controller.signal,
        timeoutMs: 5,
      }),
    ).rejects.toMatchObject({
      details: { kind: "timeout", cause },
    })
    expect(controller.signal.aborted).toBe(false)
  })

  it("reports caller cancellation even when the caller uses a TimeoutError reason", async () => {
    const controller = new AbortController()
    const cause = new DOMException("Caller deadline", "TimeoutError")
    const fetch = vi.fn<typeof globalThis.fetch>().mockImplementation(
      (_url, init) =>
        new Promise((_, reject) => {
          const signal = init?.signal
          signal?.addEventListener(
            "abort",
            () => {
              reject(cause)
            },
            { once: true },
          )
        }),
    )
    vi.stubGlobal("fetch", fetch)

    const request = apiRequest("/users", { decode, signal: controller.signal })
    controller.abort(cause)

    await expect(request).rejects.toMatchObject({
      details: { kind: "aborted", cause },
    })
  })

  it("rejects paths outside the configured API prefix before fetching", async () => {
    const fetch = vi.fn()
    vi.stubEnv("VITE_API_BASE_URL", "/api/v1")
    vi.stubGlobal("fetch", fetch)

    await expect(apiRequest("/../users", { decode })).rejects.toMatchObject({
      details: { kind: "configuration" },
    })
    expect(fetch).not.toHaveBeenCalled()
  })

  it("reports malformed request headers before fetching", async () => {
    const fetch = vi.fn()
    vi.stubGlobal("fetch", fetch)

    await expect(
      apiRequest("/users", { decode, headers: { "Invalid Name": "value" } }),
    ).rejects.toMatchObject({ details: { kind: "configuration" } })
    expect(fetch).not.toHaveBeenCalled()
  })

  it("sends cookies and marks mutating requests with the CSRF header", async () => {
    const fetch = vi
      .fn<typeof globalThis.fetch>()
      .mockImplementation(() =>
        Promise.resolve(new Response(null, { status: 204 })),
      )
    vi.stubGlobal("fetch", fetch)
    const ignore = () => undefined

    await apiRequest("/me", { decode: ignore })
    await apiRequest("/auth/login", { method: "post", decode: ignore })
    await apiRequest("/things/1", { method: "DELETE", decode: ignore })

    const calls = fetch.mock.calls.map(([, init]) => ({
      method: init?.method,
      credentials: init?.credentials,
      csrf: new Headers(init?.headers).get("X-Path-CSRF"),
    }))
    expect(calls).toEqual([
      { method: "GET", credentials: "include", csrf: null },
      { method: "POST", credentials: "include", csrf: "1" },
      { method: "DELETE", credentials: "include", csrf: "1" },
    ])
  })

  it("reports an expired session to the unauthorized handler", async () => {
    const onUnauthorized = vi.fn()
    setUnauthorizedHandler(onUnauthorized)
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockImplementation(() =>
          Promise.resolve(
            Response.json(
              { code: "unauthorized", message: "Sign in" },
              { status: 401 },
            ),
          ),
        ),
    )

    const request = apiRequest("/me", { decode })
    await expect(request).rejects.toMatchObject({
      details: { kind: "http", status: 401 },
    })
    expect(onUnauthorized).toHaveBeenCalledTimes(1)

    await expect(
      apiRequest("/auth/login", { decode, onUnauthorized: "throw" }),
    ).rejects.toBeInstanceOf(ApiError)
    expect(onUnauthorized).toHaveBeenCalledTimes(1)
  })

  it("does not report other HTTP errors as an expired session", async () => {
    const onUnauthorized = vi.fn()
    setUnauthorizedHandler(onUnauthorized)
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(new Response("nope", { status: 403 })),
    )

    await expect(apiRequest("/me", { decode })).rejects.toBeInstanceOf(ApiError)
    expect(onUnauthorized).not.toHaveBeenCalled()
  })

  it("exposes the status and error code of an API error", () => {
    const error = new ApiError("x", {
      kind: "http",
      status: 429,
      body: { code: "rate_limited", message: "Slow down" },
    })
    expect(isApiErrorStatus(error, 429)).toBe(true)
    expect(isApiErrorStatus(error, 401)).toBe(false)
    expect(apiErrorCode(error)).toBe("rate_limited")
    expect(apiErrorCode(new Error("x"))).toBeUndefined()
    expect(
      apiErrorCode(new ApiError("x", { kind: "http", status: 500, body: "x" })),
    ).toBeUndefined()
  })
})
