import { presetRange, type DateRange } from "@/features/query/date-range"
import { HEATMAP_KINDS, type HeatmapKind } from "@/lib/api/heatmaps"

/** The heatmap API reads at most 92 days. */
export const HEATMAP_RANGES = ["7d", "30d", "3m"] as const
export type HeatmapRange = (typeof HEATMAP_RANGES)[number]
export const DEFAULT_HEATMAP_RANGE: HeatmapRange = "30d"

/** `/heatmaps?screen=Checkout&kind=rage&range=7d`; defaults stay out of the URL. */
export type HeatmapsSearch = {
  screen?: string
  kind?: Exclude<HeatmapKind, "all">
  range?: HeatmapRange
}

export function validateHeatmapsSearch(
  search: Record<string, unknown>,
): HeatmapsSearch {
  const screen =
    typeof search.screen === "string" && search.screen.trim() !== ""
      ? search.screen.slice(0, 255)
      : undefined
  const kind = HEATMAP_KINDS.find((value) => value === search.kind)
  const range = HEATMAP_RANGES.find((value) => value === search.range)
  return {
    screen,
    kind: kind === "all" ? undefined : kind,
    range: range === DEFAULT_HEATMAP_RANGE ? undefined : range,
  }
}

export function heatmapRange(search: HeatmapsSearch, today: string): DateRange {
  return presetRange(search.range ?? DEFAULT_HEATMAP_RANGE, today)
}
