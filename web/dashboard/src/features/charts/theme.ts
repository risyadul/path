import { useSyncExternalStore } from "react"
import type { ChartTheme } from "./types"

export const CHART_SERIES_TOKENS = Array.from(
  { length: 8 },
  (_, index) => `--chart-${String(index + 1)}`,
)

let canvasContext: CanvasRenderingContext2D | null | undefined

/**
 * Resolves a CSS colour (including oklch) to `rgb()` so ECharts can derive
 * hover and opacity variants from it.
 */
function toRgb(color: string): string {
  if (canvasContext === undefined) {
    try {
      canvasContext = document
        .createElement("canvas")
        .getContext("2d", { willReadFrequently: true })
    } catch {
      canvasContext = null
    }
  }
  if (!canvasContext || color === "") return color
  canvasContext.clearRect(0, 0, 1, 1)
  canvasContext.fillStyle = "#000"
  canvasContext.fillStyle = color
  canvasContext.fillRect(0, 0, 1, 1)
  const [r = 0, g = 0, b = 0] = canvasContext.getImageData(0, 0, 1, 1).data
  return `rgb(${String(r)}, ${String(g)}, ${String(b)})`
}

/** Reads the chart colours from the tokens on `<html>` for the active theme. */
export function readChartTheme(): ChartTheme {
  const style = getComputedStyle(document.documentElement)
  const token = (name: string) => toRgb(style.getPropertyValue(name).trim())
  return {
    series: CHART_SERIES_TOKENS.map(token),
    text: token("--text"),
    textMuted: token("--text-muted"),
    rule: token("--rule"),
    ruleStrong: token("--rule-strong"),
    surfaceRaised: token("--surface-raised"),
    fontSans: style.getPropertyValue("--font-sans").trim() || "sans-serif",
    fontMono: style.getPropertyValue("--font-mono").trim() || "monospace",
  }
}

const darkQuery = () => window.matchMedia("(prefers-color-scheme: dark)")

function subscribeTheme(onChange: () => void) {
  const media = darkQuery()
  media.addEventListener("change", onChange)
  const observer = new MutationObserver(onChange)
  observer.observe(document.documentElement, {
    attributes: true,
    attributeFilter: ["data-theme"],
  })
  return () => {
    media.removeEventListener("change", onChange)
    observer.disconnect()
  }
}

const themeKey = () =>
  `${document.documentElement.dataset.theme ?? "system"}:${String(darkQuery().matches)}`

/** Changes whenever the light/dark theme changes, so charts can redraw with new colours. */
export function useThemeKey(): string {
  return useSyncExternalStore(subscribeTheme, themeKey)
}
