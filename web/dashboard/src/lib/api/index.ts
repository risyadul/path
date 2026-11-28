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
}

function requestUrl(path: `/${string}`): URL {
  const base = new URL(
    import.meta.env.VITE_API_BASE_URL || "/",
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

  let response: Response
  let text: string
  try {
    response = await fetch(url, { ...init, headers, signal })
    text = await response.text()
  } catch (cause) {
    throw transportError(cause, signal, timeoutSignal)
  }

  if (!response.ok) {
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
