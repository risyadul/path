import type {
  EventMarker,
  Frame,
  ReplayChunk,
  ScreenChange,
  Touch,
  Viewport,
} from "@/lib/replay/decode"

/** A stretch this long without frames, touches or screen changes is idle. */
export const IDLE_GAP_MS = 5_000
/** Touches stay visible this long, fading out, so taps are readable. */
export const TOUCH_TRAIL_MS = 600

export type Span = { from: number; to: number }

/** Chunks either side of the playhead's chunk that stay decoded. */
export const WINDOW_RADIUS = 3
/** Chunks after the window that download ahead of the playhead. */
export const WINDOW_PREFETCH = 1

/**
 * Everything the player draws, merged from decoded chunks and sorted by
 * time. Times are absolute epoch milliseconds; the player works with
 * offsets from `startMs`.
 */
export type Timeline = {
  startMs: number
  endMs: number
  frames: Frame[]
  touches: Touch[]
  screens: ScreenChange[]
  viewports: Viewport[]
  markers: EventMarker[]
  /** Idle stretches (absolute ms), skipped when "skip inactivity" is on. */
  idle: Span[]
}

const byTime = (a: { tMs: number }, b: { tMs: number }) => a.tMs - b.tMs

/**
 * `pending` lists stretches whose chunks are not decoded (outside the
 * player's window, still loading, or failed); they never count as idle.
 */
export function buildTimeline(
  chunks: readonly ReplayChunk[],
  bounds?: { startMs: number; endMs: number },
  pending: readonly Span[] = [],
): Timeline {
  const timeline: Timeline = {
    startMs: bounds?.startMs ?? Number.POSITIVE_INFINITY,
    endMs: bounds?.endMs ?? Number.NEGATIVE_INFINITY,
    frames: [],
    touches: [],
    screens: [],
    viewports: [],
    markers: [],
    idle: [],
  }
  for (const chunk of chunks) {
    if (!bounds) {
      timeline.startMs = Math.min(timeline.startMs, chunk.startedAtMs)
      timeline.endMs = Math.max(timeline.endMs, chunk.endedAtMs)
    }
    for (const record of chunk.records) {
      switch (record.kind) {
        case "frame":
          timeline.frames.push(record)
          break
        case "touch":
          timeline.touches.push(record)
          break
        case "screen":
          timeline.screens.push(record)
          break
        case "viewport":
          timeline.viewports.push(record)
          break
        case "event":
          timeline.markers.push(record)
          break
      }
    }
  }
  if (!Number.isFinite(timeline.startMs)) {
    timeline.startMs = 0
    timeline.endMs = 0
  }
  for (const list of [
    timeline.frames,
    timeline.touches,
    timeline.screens,
    timeline.viewports,
    timeline.markers,
  ]) {
    list.sort(byTime)
  }
  timeline.idle = idleSpans(timeline, pending)
  return timeline
}

/**
 * Gaps of at least IDLE_GAP_MS between activity, as absolute spans. Every
 * moment inside a pending span counts as activity.
 */
export function idleSpans(
  timeline: Pick<
    Timeline,
    "startMs" | "endMs" | "frames" | "touches" | "screens"
  >,
  pending: readonly Span[] = [],
): Span[] {
  const point = (t: number): Span => ({ from: t, to: t })
  const activity = [
    point(timeline.startMs),
    ...timeline.frames.map((r) => point(r.tMs)),
    ...timeline.touches.map((r) => point(r.tMs)),
    ...timeline.screens.map((r) => point(r.tMs)),
    ...pending,
    point(timeline.endMs),
  ].sort((a, b) => a.from - b.from)
  const spans: Span[] = []
  let reach = activity[0]?.to ?? timeline.startMs
  for (const next of activity.slice(1)) {
    // Keep a second of context on both sides of a skipped stretch.
    if (next.from - reach >= IDLE_GAP_MS)
      spans.push({ from: reach + 1000, to: next.from - 1000 })
    reach = Math.max(reach, next.to)
  }
  return spans
}

/** The chunk under the playhead: the last one starting at or before t, else the first. */
export function chunkIndexAt(
  chunks: readonly { startMs: number }[],
  t: number,
): number {
  // Binary search: the player calls this on every animation frame.
  let low = 0
  let high = chunks.length - 1
  let found = 0
  while (low <= high) {
    const mid = (low + high) >> 1
    if ((chunks[mid]?.startMs ?? 0) <= t) {
      found = mid
      low = mid + 1
    } else {
      high = mid - 1
    }
  }
  return found
}

/** Chunk indexes to keep decoded around `center`, inclusive. */
export function chunkWindow(
  center: number,
  count: number,
  radius = WINDOW_RADIUS,
): { from: number; to: number } {
  return {
    from: Math.max(0, center - radius),
    to: Math.min(count - 1, center + radius + WINDOW_PREFETCH),
  }
}

/** Index of the last item at or before t, or -1. Items are sorted by tMs. */
export function lastAtOrBefore(items: readonly { tMs: number }[], t: number) {
  let low = 0
  let high = items.length - 1
  let found = -1
  while (low <= high) {
    const mid = (low + high) >> 1
    if ((items[mid]?.tMs ?? 0) <= t) {
      found = mid
      low = mid + 1
    } else {
      high = mid - 1
    }
  }
  return found
}

export const frameAt = (timeline: Timeline, t: number) =>
  timeline.frames[lastAtOrBefore(timeline.frames, t)]

export const screenAt = (timeline: Timeline, t: number) =>
  timeline.screens[lastAtOrBefore(timeline.screens, t)]

/** The viewport in effect at t; before the first one, the first one. */
export const viewportAt = (timeline: Timeline, t: number) =>
  timeline.viewports[Math.max(0, lastAtOrBefore(timeline.viewports, t))]

/** Touches in (t - TOUCH_TRAIL_MS, t] with their age in ms. */
export function touchesNear(timeline: Timeline, t: number) {
  const last = lastAtOrBefore(timeline.touches, t)
  const recent: { touch: Touch; age: number }[] = []
  for (let i = last; i >= 0; i -= 1) {
    const touch = timeline.touches[i]
    if (!touch) break
    const age = t - touch.tMs
    if (age >= TOUCH_TRAIL_MS) break
    recent.push({ touch, age })
  }
  return recent
}

/** Where playback continues from t: the end of the idle span t is in, or t. */
export function skipIdle(idle: readonly Span[], t: number): number {
  for (const span of idle) {
    if (t >= span.from && t < span.to) return span.to
    if (span.from > t) break
  }
  return t
}

/** Active stretches between idle spans, for the timeline track. */
export function activeSpans(timeline: Timeline): Span[] {
  const spans: Span[] = []
  let cursor = timeline.startMs
  for (const span of timeline.idle) {
    if (span.from > cursor) spans.push({ from: cursor, to: span.from })
    cursor = span.to
  }
  if (timeline.endMs > cursor) spans.push({ from: cursor, to: timeline.endMs })
  return spans
}

/** m:ss, or h:mm:ss past an hour. */
export function formatPlayhead(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000))
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const seconds = String(total % 60).padStart(2, "0")
  return hours > 0
    ? `${String(hours)}:${String(minutes).padStart(2, "0")}:${seconds}`
    : `${String(minutes)}:${seconds}`
}
