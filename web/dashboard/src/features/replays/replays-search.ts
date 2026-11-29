import { presetRange, type DateRange } from "@/features/query/date-range"

export const REPLAY_RANGES = ["today", "7d", "30d", "3m"] as const
export type ReplayRange = (typeof REPLAY_RANGES)[number]
export const DEFAULT_REPLAY_RANGE: ReplayRange = "7d"

const MAX_TEXT = 255
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

/** `/replays?range=30d&person=…&screen=Checkout`; defaults stay out of the URL. */
export type ReplaysSearch = {
  range?: ReplayRange
  person?: string
  screen?: string
}

const text = (value: unknown) =>
  typeof value === "string" && value.trim() !== ""
    ? value.trim().slice(0, MAX_TEXT)
    : undefined

export function validateReplaysSearch(
  search: Record<string, unknown>,
): ReplaysSearch {
  const range = REPLAY_RANGES.find((value) => value === search.range)
  const person = text(search.person)
  return {
    range: range === DEFAULT_REPLAY_RANGE ? undefined : range,
    person: person && UUID.test(person) ? person.toLowerCase() : undefined,
    screen: text(search.screen),
  }
}

export function replaysRange(search: ReplaysSearch, today: string): DateRange {
  return presetRange(search.range ?? DEFAULT_REPLAY_RANGE, today)
}

/**
 * `/replays/$sessionId?at=1764374400000` starts the player at an absolute
 * time (epoch ms), so links from an event land on that moment.
 */
export type PlayerSearch = { at?: number }

const YEAR_2020_MS = 1_577_836_800_000

export function validatePlayerSearch(
  search: Record<string, unknown>,
): PlayerSearch {
  const value = Number(search.at)
  return Number.isInteger(value) && value > YEAR_2020_MS ? { at: value } : {}
}
