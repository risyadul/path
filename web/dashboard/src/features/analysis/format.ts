import type { Granularity } from "@/lib/api/analysis"

/** Label for a "load more" button across its loading and failed states. */
export function loadMoreLabel(
  { loading, failed }: { loading: boolean; failed: boolean },
  idle: string,
): string {
  if (loading) return "Loading…"
  if (failed) return "Couldn't load. Try again"
  return idle
}

const integer = new Intl.NumberFormat("en-US")
const decimal = new Intl.NumberFormat("en-US", { maximumFractionDigits: 2 })
const compact = new Intl.NumberFormat("en-US", {
  notation: "compact",
  maximumFractionDigits: 1,
})

/** Counts keep every digit; averages (per user) show up to two decimals. */
export function formatNumber(value: number): string {
  return Number.isInteger(value) ? integer.format(value) : decimal.format(value)
}

export const formatCompact = (value: number) => compact.format(value)

/** A 0..1 ratio as a percentage with one decimal. */
export function formatPercent(ratio: number, digits = 1): string {
  if (!Number.isFinite(ratio)) return "–"
  return `${(ratio * 100).toFixed(digits)}%`
}

/** Signed change between two totals, or null when there is no baseline. */
export function percentChange(
  current: number,
  previous: number,
): number | null {
  if (previous === 0) return null
  return (current - previous) / previous
}

export function formatSeconds(seconds: number | null | undefined): string {
  if (seconds === null || seconds === undefined || !Number.isFinite(seconds)) {
    return "–"
  }
  if (seconds < 60) return `${String(Math.round(seconds))} s`
  if (seconds < 3_600) return `${String(Math.round(seconds / 60))} min`
  if (seconds < 86_400) return `${(seconds / 3_600).toFixed(1)} h`
  return `${(seconds / 86_400).toFixed(1)} d`
}

const bucketFormats: Record<Granularity, Intl.DateTimeFormat> = {
  hour: new Intl.DateTimeFormat("en-US", {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    timeZone: "UTC",
  }),
  day: new Intl.DateTimeFormat("en-US", {
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  }),
  week: new Intl.DateTimeFormat("en-US", {
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  }),
}

/** Label for a time bucket; weeks are labelled by their first day. */
export function formatBucket(iso: string, granularity: Granularity): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  const label = bucketFormats[granularity].format(date)
  return granularity === "week" ? `Wk of ${label}` : label
}

const dateTime = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
  year: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
})

/** Local date and time for "first seen" style values. */
export function formatDateTime(iso: string): string {
  const date = new Date(iso)
  return Number.isNaN(date.getTime()) ? "–" : dateTime.format(date)
}
