import type { RetentionRequest } from "@/lib/api/analysis"
import { resolveRange } from "../query/date-range"
import { periodsOf, type RetentionSearch } from "./retention-search"

/** The Retention API body for the URL state, or `null` until both events are chosen. */
export function buildRetentionRequest(
  search: RetentionSearch,
  today: string,
): RetentionRequest | null {
  if (!search.start || !search.return) return null
  const range = resolveRange(search, today)
  return {
    date_from: range.from,
    date_to: range.to,
    start_event: search.start,
    return_event: search.return,
    period: search.period ?? "day",
    periods: periodsOf(search),
    filters: search.filters ?? [],
  }
}
