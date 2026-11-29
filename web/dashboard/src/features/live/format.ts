const pad = (value: number, length = 2) => String(value).padStart(length, "0")

/** Local wall-clock time split into seconds and milliseconds, for dense rows. */
export function formatClock(iso: string): { time: string; millis: string } {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return { time: "--:--:--", millis: "---" }
  return {
    time: `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`,
    millis: pad(date.getMilliseconds(), 3),
  }
}

export function formatAgo(ms: number): string {
  const seconds = Math.max(0, Math.round(ms / 1000))
  if (seconds < 2) return "just now"
  if (seconds < 60) return `${String(seconds)} s ago`
  return `${String(Math.round(seconds / 60))} min ago`
}

export function formatDuration(ms: number): string {
  if (ms < 1000) return `${String(Math.round(ms))} ms`
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)} s`
  return `${String(Math.round(ms / 60_000))} min`
}

export const formatCount = (value: number) => value.toLocaleString("en-US")

/** Last eight characters: UUIDv7 IDs share their leading timestamp. */
export const shortId = (id: string) => id.slice(-8)

/** Shown for a value the SDK did not report (null from the API). */
export const MISSING = "—"

/** Joins the reported parts; MISSING when there are none. */
export function joinReported(
  parts: readonly (string | number | null | undefined)[],
  separator = " ",
): string {
  const reported = parts.filter(
    (part): part is string | number =>
      part !== null && part !== undefined && part !== "",
  )
  return reported.length > 0 ? reported.map(String).join(separator) : MISSING
}
