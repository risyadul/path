import type { Me, PathEvent } from "@/lib/api/schemas"
import { vi } from "vitest"

export const projects = [
  { id: "p1", name: "Kopi Nusantara · Android" },
  { id: "p2", name: "Kopi Nusantara · iOS" },
]

export const me: Me = {
  user: { id: "user-1", email: "owner@example.com" },
  projects,
}

type Reply =
  | Response
  | ((url: URL, init: RequestInit | undefined) => unknown)
  | object
  | null

export type ApiRoutes = Partial<Record<string, Reply>>

export function apiError(status: number, code: string, message = code) {
  return Response.json({ code, message }, { status })
}

/** The URL a stubbed `fetch` was called with. */
export function urlOf(input: RequestInfo | URL | undefined): URL {
  if (input === undefined) throw new Error("fetch was not called")
  if (input instanceof Request) return new URL(input.url)
  return new URL(input instanceof URL ? input.href : input)
}

function routeKey(method: string, url: URL) {
  const path = url.pathname
    .replace(/^\/api\/v1/, "")
    .replace(/^\/projects\/[^/]+\/events\/([^/]+)$/, (_match, last: string) =>
      last === "live"
        ? "/projects/:project/events/live"
        : "/projects/:project/events/:event",
    )
  return `${method} ${path}`
}

/**
 * Stubs `fetch` with a tiny API: keys look like `GET /me` or
 * `GET /projects/:project/events/live`. Values are JSON bodies, `Response`s
 * or functions returning either. Unknown routes answer 404.
 */
export function installApi(routes: ApiRoutes) {
  const fetch = vi.fn<typeof globalThis.fetch>((input, init) => {
    const url = urlOf(input)
    const method = (init?.method ?? "GET").toUpperCase()
    const reply = routes[routeKey(method, url)]
    const value: unknown =
      typeof reply === "function" ? reply(url, init) : reply
    if (value === undefined) {
      return Promise.resolve(apiError(404, "not_found"))
    }
    if (value instanceof Response) return Promise.resolve(value.clone())
    if (value === null)
      return Promise.resolve(new Response(null, { status: 204 }))
    return Promise.resolve(Response.json(value))
  })
  vi.stubGlobal("fetch", fetch)
  return fetch
}

let sequence = 0

export function makeEvent(overrides: Partial<PathEvent> = {}): PathEvent {
  sequence += 1
  const id = `019c9000-d100-7000-8000-${String(sequence).padStart(12, "0")}`
  const received = new Date(Date.UTC(2026, 10, 29, 4, 0, 0) + sequence * 1000)
  return {
    event_id: id,
    event: "Order Placed",
    type: "track",
    timestamp: new Date(received.getTime() - 250).toISOString(),
    received_at: received.toISOString(),
    anonymous_id: "c2b9e07a-928f-4125-ab13-bc76f8051ac3",
    user_id: "u_40210",
    person_id: "5a2b7c1e-1111-4222-8333-944455556666",
    session_id: "019c9000-d000-7000-8000-000000000001",
    screen: { name: "Checkout", seq: 3, previous: "Cart" },
    properties: { order_id: "ord_120044", items: "2" },
    context: {
      app: { version: "2.14.0", build: "214" },
      os: { name: "Android", version: "16" },
      device: { model: "Pixel 9", manufacturer: "Google" },
      network: { type: "wifi", carrier: "" },
      locale: "id-ID",
      sdk: { name: "path-android", version: "1.0.0" },
    },
    element: null,
    network: null,
    ...overrides,
  }
}

/**
 * jsdom has no layout. Give the event scroller a viewport and rows their
 * collapsed height so the virtualiser renders a realistic window.
 */
export function installLayout({ viewport = 640 }: { viewport?: number } = {}) {
  const isScroller = (element: Element) =>
    element instanceof HTMLElement &&
    (element.dataset.testid === "event-scroller" ||
      element.dataset.testid === "person-scroller")
  const viewportHeight = vi
    .spyOn(Element.prototype, "clientHeight", "get")
    .mockImplementation(function (this: Element) {
      return isScroller(this) ? viewport : 0
    })
  const viewportWidth = vi
    .spyOn(Element.prototype, "clientWidth", "get")
    .mockImplementation(function (this: Element) {
      return isScroller(this) ? 1200 : 0
    })
  const rowHeight = vi
    .spyOn(HTMLElement.prototype, "offsetHeight", "get")
    .mockImplementation(function (this: HTMLElement) {
      if (this.tagName === "LI" && this.dataset.index !== undefined) {
        return this.querySelector('[aria-expanded="true"]') ? 400 : 32
      }
      return 0
    })
  vi.stubGlobal("matchMedia", (query: string): Partial<MediaQueryList> => ({
    matches: false,
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }))
  Element.prototype.scrollTo = function scrollTo(
    this: Element,
    options?: ScrollToOptions | number,
  ) {
    if (typeof options === "object") this.scrollTop = options.top ?? 0
  }
  return () => {
    viewportHeight.mockRestore()
    viewportWidth.mockRestore()
    rowHeight.mockRestore()
  }
}

export type CapturedRequest = {
  url: URL
  method: string
  headers: Headers
  body: unknown
}

/** Every request a stubbed `fetch` received, with JSON bodies parsed. */
export function requests(
  fetch: ReturnType<typeof installApi>,
): CapturedRequest[] {
  return fetch.mock.calls.map(([input, init]) => ({
    url: urlOf(input),
    method: (init?.method ?? "GET").toUpperCase(),
    headers: new Headers(init?.headers),
    body:
      typeof init?.body === "string"
        ? (JSON.parse(init.body) as unknown)
        : undefined,
  }))
}

/** Narrows away `undefined`/`null`, failing the test when it is missing. */
export function defined<T>(value: T | null | undefined, what = "value"): T {
  if (value === null || value === undefined) {
    throw new Error(`Expected ${what} to be defined`)
  }
  return value
}

/** The JSON body a stubbed endpoint received, for `(url, init)` replies. */
export function jsonBody(init: RequestInit | undefined): unknown {
  return typeof init?.body === "string"
    ? (JSON.parse(init.body) as unknown)
    : undefined
}
