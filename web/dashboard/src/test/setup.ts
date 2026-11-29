import "@testing-library/jest-dom/vitest"
import { cleanup } from "@testing-library/react"
import { afterEach, vi } from "vitest"

afterEach(cleanup)

// jsdom has no layout engine: charts are covered by their pure option
// builders, so the ECharts runtime is replaced with a recorder.
vi.mock("@/features/charts/runtime", () => ({
  mountChart: () => ({
    update: () => undefined,
    resize: () => undefined,
    dispose: () => undefined,
  }),
}))

Element.prototype.scrollIntoView = function scrollIntoView() {
  // jsdom does not scroll.
}

class ResizeObserverStub {
  observe() {
    // jsdom has no layout to observe.
  }
  unobserve() {
    // jsdom has no layout to observe.
  }
  disconnect() {
    // jsdom has no layout to observe.
  }
}
globalThis.ResizeObserver = ResizeObserverStub

// jsdom has no media queries; report the light theme and no reduced motion.
window.matchMedia = (query: string) =>
  ({
    matches: false,
    media: query,
    onchange: null,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    dispatchEvent: () => false,
  }) as unknown as MediaQueryList

// jsdom has no canvas: the replay stage and heatmap draw nothing in tests and
// expose their state as text instead.
HTMLCanvasElement.prototype.getContext = (() =>
  null) as typeof HTMLCanvasElement.prototype.getContext
