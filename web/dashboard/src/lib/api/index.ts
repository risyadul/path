type ApiErrorDetails =
  | { kind: "configuration"; cause: unknown }
  | { kind: "aborted"; cause: unknown }
  | { kind: "timeout"; cause: unknown }
  | { kind: "network"; cause: unknown }
  | { kind: "http"; status: number; body: unknown }
  | { kind: "decode"; cause: unknown }

export class ApiError extends Error {
  constructor(
    message: string,
    readonly details: ApiErrorDetails,
  ) {
    super(message, "cause" in details ? { cause: details.cause } : undefined)
    this.name = "ApiError"
  }
}

type ApiRequestOptions<T> = RequestInit & {
  decode: (body: unknown) => T
  timeoutMs?: number
  /**
   * `notify` (default) reports a 401 to the registered unauthorized handler
   * before throwing. `throw` only throws, for callers that handle it themselves
   * (sign-in, the route guard).
   */
  onUnauthorized?: "notify" | "throw"
}

/** Default API location; the dashboard and the API share an origin behind Caddy. */
export const DEFAULT_API_BASE = "/api/v1"
export const CSRF_HEADER = "X-Path-CSRF"

/** `/projects/{id}` with the ID encoded, the prefix of every project route. */
export const projectPath = (projectId: string) =>
  `/projects/${encodeURIComponent(projectId)}` as const

const SAFE_METHODS = new Set(["GET", "HEAD", "OPTIONS"])

let unauthorizedHandler: (() => void) | undefined

/** Registers what happens when the session has expired (normally: go to sign-in). */
export function setUnauthorizedHandler(handler: (() => void) | undefined) {
  unauthorizedHandler = handler
}

export function isApiErrorStatus(error: unknown, status: number): boolean {
  return (
    error instanceof ApiError &&
    error.details.kind === "http" &&
    error.details.status === status
  )
}

/** The `code` of a `{"code","message"}` error body, when the API sent one. */
export function apiErrorCode(error: unknown): string | undefined {
  if (!(error instanceof ApiError) || error.details.kind !== "http") return
  const { body } = error.details
  if (typeof body !== "object" || body === null || !("code" in body)) return
  return typeof body.code === "string" ? body.code : undefined
}

function requestUrl(path: `/${string}`): URL {
  const base = new URL(
    import.meta.env.VITE_API_BASE_URL || DEFAULT_API_BASE,
    window.location.origin,
  )

  if (base.protocol !== "http:" && base.protocol !== "https:") {
    throw new TypeError("The API base URL must use HTTP or HTTPS")
  }

  const prefix = base.pathname.replace(/\/+$/, "")
  const url = new URL(`.${path}`, `${base.origin}${prefix}/`)

  if (url.origin !== base.origin || !url.pathname.startsWith(`${prefix}/`)) {
    throw new TypeError("The request path must stay inside the API base URL")
  }

  return url
}

function transportError(
  cause: unknown,
  signal: AbortSignal,
  timeoutSignal: AbortSignal,
): ApiError {
  if (timeoutSignal.aborted && signal.reason === timeoutSignal.reason) {
    return new ApiError("The API request timed out", { kind: "timeout", cause })
  }

  const isAbortError =
    typeof cause === "object" &&
    cause !== null &&
    "name" in cause &&
    cause.name === "AbortError"

  if (signal.aborted || isAbortError) {
    return new ApiError("The API request was aborted", {
      kind: "aborted",
      cause,
    })
  }

  return new ApiError("The API request failed", { kind: "network", cause })
}

function httpErrorBody(text: string): unknown {
  if (text === "") return undefined

  try {
    return JSON.parse(text)
  } catch {
    return text
  }
}

export async function apiRequest<T>(
  path: `/${string}`,
  {
    decode,
    signal: callerSignal,
    timeoutMs = 30_000,
    onUnauthorized = "notify",
    ...init
  }: ApiRequestOptions<T>,
): Promise<T> {
  let url: URL
  let headers: Headers
  let timeoutSignal: AbortSignal
  let signal: AbortSignal
  try {
    url = requestUrl(path)
    headers = new Headers(init.headers)
    timeoutSignal = AbortSignal.timeout(timeoutMs)
    signal = callerSignal
      ? AbortSignal.any([callerSignal, timeoutSignal])
      : timeoutSignal
  } catch (cause) {
    throw new ApiError("Invalid API request configuration", {
      kind: "configuration",
      cause,
    })
  }

  if (!headers.has("Accept")) headers.set("Accept", "application/json")
  const method = (init.method ?? "GET").toUpperCase()
  if (!SAFE_METHODS.has(method)) headers.set(CSRF_HEADER, "1")

  let response: Response
  let text: string
  try {
    response = await fetch(url, {
      ...init,
      method,
      headers,
      signal,
      credentials: "include",
    })
    text = await response.text()
  } catch (cause) {
    throw transportError(cause, signal, timeoutSignal)
  }

  if (!response.ok) {
    if (response.status === 401 && onUnauthorized === "notify") {
      unauthorizedHandler?.()
    }
    throw new ApiError(`API request returned HTTP ${String(response.status)}`, {
      kind: "http",
      status: response.status,
      body: httpErrorBody(text),
    })
  }

  try {
    const body: unknown = text === "" ? undefined : JSON.parse(text)
    return decode(body)
  } catch (cause) {
    throw new ApiError("Could not decode the API response", {
      kind: "decode",
      cause,
    })
  }
}

/**
 * GETs binary data (replay chunks). The browser removes the gzip
 * Content-Encoding before the bytes reach us.
 */
export async function apiBytes(
  path: `/${string}`,
  {
    signal: callerSignal,
    timeoutMs = 60_000,
  }: { signal?: AbortSignal; timeoutMs?: number } = {},
): Promise<Uint8Array> {
  let url: URL
  let timeoutSignal: AbortSignal
  let signal: AbortSignal
  try {
    url = requestUrl(path)
    timeoutSignal = AbortSignal.timeout(timeoutMs)
    signal = callerSignal
      ? AbortSignal.any([callerSignal, timeoutSignal])
      : timeoutSignal
  } catch (cause) {
    throw new ApiError("Invalid API request configuration", {
      kind: "configuration",
      cause,
    })
  }

  let response: Response
  let body: ArrayBuffer
  try {
    response = await fetch(url, {
      headers: { Accept: "application/x-protobuf" },
      signal,
      credentials: "include",
    })
    body = await response.arrayBuffer()
  } catch (cause) {
    throw transportError(cause, signal, timeoutSignal)
  }
  if (!response.ok) {
    if (response.status === 401) unauthorizedHandler?.()
    throw new ApiError(`API request returned HTTP ${String(response.status)}`, {
      kind: "http",
      status: response.status,
      body: httpErrorBody(new TextDecoder().decode(body)),
    })
  }
  return new Uint8Array(body)
}
