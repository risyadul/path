import type { ParityReport, ParityStatus } from "@/lib/api/parity"

const dayShort = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
  timeZone: "UTC",
})

/** "Nov 28" for a YYYY-MM-DD day. */
export function formatDayShort(day: string): string {
  const date = new Date(`${day}T00:00:00Z`)
  return Number.isNaN(date.getTime()) ? day : dayShort.format(date)
}

/** A signed ratio as a percentage: +1.4%, −0.3%, 0.0%. */
export function formatDiff(ratio: number, signed = true): string {
  if (!Number.isFinite(ratio)) return "–"
  const percent = (Math.abs(ratio) * 100).toFixed(1)
  if (!signed || percent === "0.0") return `${percent}%`
  return `${ratio < 0 ? "−" : "+"}${percent}%`
}

/** Every day of the report window, oldest first. */
export function windowDays(window: ParityReport["window"]): string[] {
  if (!window) return []
  const days: string[] = []
  const end = Date.parse(`${window.to}T00:00:00Z`)
  for (
    let t = Date.parse(`${window.from}T00:00:00Z`);
    t <= end && days.length < 366;
    t += 86_400_000
  ) {
    days.push(new Date(t).toISOString().slice(0, 10))
  }
  return days
}

export const STATUS_LABEL: Record<ParityStatus, string> = {
  pass: "Gate passed",
  fail: "Gate failing",
  insufficient_data: "Not enough data",
  stale: "Stale",
}
