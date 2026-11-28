import { isApiErrorStatus } from "@/lib/api"
import { fetchLiveEvents, LIVE_PAGE_LIMIT } from "@/lib/api/events"
import type { PathEvent } from "@/lib/api/schemas"
import {
  useEffect,
  useReducer,
  useRef,
  useState,
  useSyncExternalStore,
} from "react"
import { mergeEvents } from "./merge-events"

export const POLL_INTERVAL_MS = 2_000
const MAX_RETRY_DELAY_MS = 30_000

export type LiveStreamState = {
  events: PathEvent[]
  /** IDs added by the latest poll, empty for the first load. */
  fresh: ReadonlySet<string>
  hasLoaded: boolean
  lastUpdatedAt: number | null
  error: unknown
}

type Action =
  | { type: "received"; events: readonly PathEvent[]; at: number }
  | { type: "failed"; error: unknown }

const initialState: LiveStreamState = {
  events: [],
  fresh: new Set(),
  hasLoaded: false,
  lastUpdatedAt: null,
  error: null,
}

function reducer(state: LiveStreamState, action: Action): LiveStreamState {
  if (action.type === "failed") return { ...state, error: action.error }

  const { events, added } = mergeEvents(state.events, action.events)
  return {
    events,
    fresh: state.hasLoaded ? added : new Set(),
    hasLoaded: true,
    lastUpdatedAt: action.at,
    error: null,
  }
}

function subscribeVisibility(onChange: () => void) {
  document.addEventListener("visibilitychange", onChange)
  return () => {
    document.removeEventListener("visibilitychange", onChange)
  }
}

const isDocumentVisible = () => document.visibilityState !== "hidden"

function subscribeOnline(onChange: () => void) {
  window.addEventListener("online", onChange)
  window.addEventListener("offline", onChange)
  return () => {
    window.removeEventListener("online", onChange)
    window.removeEventListener("offline", onChange)
  }
}

const isOnline = () => navigator.onLine

export function retryDelay(failures: number): number {
  return Math.min(
    POLL_INTERVAL_MS * 2 ** Math.max(0, failures - 1),
    MAX_RETRY_DELAY_MS,
  )
}

/**
 * Polls the project's live events every two seconds while the tab is visible
 * and the stream is not paused. The first request returns the newest events
 * of the last 24 hours; later requests ask only for events after the cursor.
 */
export function useLiveStream(
  projectId: string,
  { paused }: { paused: boolean },
) {
  const [state, dispatch] = useReducer(reducer, initialState)
  const cursor = useRef<string | null>(null)
  const visible = useSyncExternalStore(subscribeVisibility, isDocumentVisible)
  const online = useSyncExternalStore(subscribeOnline, isOnline)
  const [attempt, setAttempt] = useState(0)

  const polling = !paused && visible

  useEffect(() => {
    if (!polling) return

    const controller = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined
    let failures = 0

    const poll = async () => {
      try {
        const page = await fetchLiveEvents(projectId, {
          after: cursor.current,
          signal: controller.signal,
        })
        if (controller.signal.aborted) return
        if (page.next_cursor) cursor.current = page.next_cursor
        failures = 0
        dispatch({ type: "received", events: page.events, at: Date.now() })
        // A full page means more are waiting: fetch them straight away.
        const delay =
          page.events.length >= LIVE_PAGE_LIMIT ? 0 : POLL_INTERVAL_MS
        timer = setTimeout(() => void poll(), delay)
      } catch (error) {
        if (controller.signal.aborted) return
        dispatch({ type: "failed", error })
        // The unauthorized handler is taking the user to sign-in.
        if (isApiErrorStatus(error, 401)) return
        failures += 1
        timer = setTimeout(() => void poll(), retryDelay(failures))
      }
    }

    void poll()
    return () => {
      controller.abort()
      clearTimeout(timer)
    }
  }, [projectId, polling, attempt])

  return {
    ...state,
    online,
    polling,
    retryNow: () => {
      setAttempt((value) => value + 1)
    },
  }
}
