import type { FunnelRequest } from "@/lib/api/analysis"
import { refBody } from "../pickers/event-ref"
import { resolveRange } from "../query/date-range"
import {
  DEFAULT_WINDOW_SECONDS,
  MIN_STEPS,
  type FunnelsSearch,
} from "./funnels-search"

/** The Funnels API body for the URL state, or `null` until there are two steps. */
export function buildFunnelRequest(
  search: FunnelsSearch,
  today: string,
): FunnelRequest | null {
  const steps = search.steps ?? []
  if (steps.length < MIN_STEPS) return null
  const range = resolveRange(search, today)
  return {
    date_from: range.from,
    date_to: range.to,
    steps: steps.map((step) => ({
      ...refBody(step),
      filters: step.filters ?? [],
    })),
    window_seconds: search.window ?? DEFAULT_WINDOW_SECONDS,
    breakdown: search.breakdown ?? null,
    filters: search.filters ?? [],
  }
}
