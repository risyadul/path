import type { Granularity } from "@/lib/api/analysis"
import {
  DEFAULT_GRANULARITY,
  DEFAULT_RANGE,
  type RangePreset,
  type SharedQuery,
} from "./query-search"

/*
 * Dates are ISO calendar days in the project timezone, which is UTC for M2.
 * Ranges are inclusive on both ends.
 */

const DAY_MS = 86_400_000

/** Hourly points are only offered for short ranges so charts stay readable. */
export const MAX_HOURLY_DAYS = 14

export const RANGE_LABELS: Record<
  RangePreset,
  { short: string; long: string }
> = {
  today: { short: "Today", long: "Today" },
  yesterday: { short: "Yesterday", long: "Yesterday" },
  "7d": { short: "7D", long: "Last 7 days" },
  "30d": { short: "30D", long: "Last 30 days" },
  "3m": { short: "3M", long: "Last 3 months" },
  "6m": { short: "6M", long: "Last 6 months" },
  "12m": { short: "12M", long: "Last 12 months" },
}

export type DateRange = { from: string; to: string }

const toDate = (iso: string) => new Date(`${iso}T00:00:00Z`)
const toIso = (date: Date) => date.toISOString().slice(0, 10)

export const todayUtc = (now: Date = new Date()) => toIso(now)

export function addDays(iso: string, days: number): string {
  return toIso(new Date(toDate(iso).getTime() + days * DAY_MS))
}

function subtractMonths(iso: string, months: number): string {
  const date = toDate(iso)
  const day = date.getUTCDate()
  date.setUTCDate(1)
  date.setUTCMonth(date.getUTCMonth() - months)
  const lastDay = new Date(
    Date.UTC(date.getUTCFullYear(), date.getUTCMonth() + 1, 0),
  ).getUTCDate()
  date.setUTCDate(Math.min(day, lastDay))
  return toIso(date)
}

/** Number of calendar days in an inclusive range. */
export function rangeDays({ from, to }: DateRange): number {
  return (
    Math.round((toDate(to).getTime() - toDate(from).getTime()) / DAY_MS) + 1
  )
}

export function presetRange(preset: RangePreset, today: string): DateRange {
  switch (preset) {
    case "today":
      return { from: today, to: today }
    case "yesterday": {
      const yesterday = addDays(today, -1)
      return { from: yesterday, to: yesterday }
    }
    case "7d":
      return { from: addDays(today, -6), to: today }
    case "30d":
      return { from: addDays(today, -29), to: today }
    case "3m":
      return { from: addDays(subtractMonths(today, 3), 1), to: today }
    case "6m":
      return { from: addDays(subtractMonths(today, 6), 1), to: today }
    case "12m":
      return { from: addDays(subtractMonths(today, 12), 1), to: today }
  }
}

/** The concrete dates a query covers: the custom range, or the preset relative to today. */
export function resolveRange(query: SharedQuery, today: string): DateRange {
  if (query.from && query.to) return { from: query.from, to: query.to }
  return presetRange(query.range ?? DEFAULT_RANGE, today)
}

/** The period of equal length that ends the day before `range` starts. */
export function previousPeriod(range: DateRange): DateRange {
  const days = rangeDays(range)
  return { from: addDays(range.from, -days), to: addDays(range.from, -1) }
}

export function hourlyAllowed(range: DateRange): boolean {
  return rangeDays(range) <= MAX_HOURLY_DAYS
}

/** The granularity actually queried: hourly falls back to daily on long ranges. */
export function effectiveGranularity(
  query: SharedQuery,
  range: DateRange,
): Granularity {
  const granularity = query.granularity ?? DEFAULT_GRANULARITY
  return granularity === "hour" && !hourlyAllowed(range) ? "day" : granularity
}

const dateFormat = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
  timeZone: "UTC",
})
const dateYearFormat = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
  year: "numeric",
  timeZone: "UTC",
})

export function formatDay(iso: string, withYear = false): string {
  const date = toDate(iso)
  if (Number.isNaN(date.getTime())) return iso
  return (withYear ? dateYearFormat : dateFormat).format(date)
}

/** "Nov 1 – Nov 29, 2026", or a single day. */
export function formatRange({ from, to }: DateRange): string {
  if (from === to) return formatDay(from, true)
  const sameYear = from.slice(0, 4) === to.slice(0, 4)
  return `${formatDay(from, !sameYear)} – ${formatDay(to, true)}`
}
