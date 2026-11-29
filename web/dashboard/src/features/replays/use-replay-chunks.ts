import { fetchReplayChunk, type ReplayChunkRef } from "@/lib/api/replays"
import { releaseFrameBitmaps } from "@/lib/canvas"
import { decodeReplayChunk, type ReplayChunk } from "@/lib/replay/decode"
import { useEffect, useMemo, useRef, useState } from "react"
import { chunkWindow, type Span } from "./timeline"

/** Chunks download a few at a time, nearest to the playhead first. */
const CONCURRENCY = 4

export type ChunkLoad = {
  /** Decoded chunks inside the window, in index order. */
  chunks: readonly ReplayChunk[]
  /** Stretches of chunks that are not decoded: outside the window, loading or failed. */
  pending: readonly Span[]
  /** The chunk under the playhead is still downloading. */
  buffering: boolean
  failed: number
  total: number
}

type Loaded = {
  key: string
  /** The window the chunks were kept for. */
  from: number
  to: number
  chunks: ReadonlyMap<number, ReplayChunk>
  failed: ReadonlySet<number>
}

const releaseChunk = (chunk: ReplayChunk) => {
  releaseFrameBitmaps(
    chunk.records.flatMap((record) =>
      record.kind === "frame" ? [record] : [],
    ),
  )
}

/**
 * Keeps the chunks around `center` (the chunk under the playhead) decoded:
 * WINDOW_RADIUS either side plus the next one, so a 5,000-chunk session
 * never sits in memory at once. Chunks that leave the window are dropped
 * and their frame bitmaps closed; they download again when the playhead
 * comes back.
 */
export function useReplayChunks(
  refs: readonly ReplayChunkRef[],
  center: number,
): ChunkLoad {
  const key = refs.map((ref) => ref.url).join("\n")
  const spans = useMemo(
    () =>
      refs.map((ref) => ({
        from: Date.parse(ref.started_at),
        to: Date.parse(ref.ended_at),
      })),
    [refs],
  )
  const { from, to } = chunkWindow(center, refs.length)
  const [state, setState] = useState<Loaded>({
    key,
    from,
    to,
    chunks: new Map(),
    failed: new Set(),
  })
  if (state.key !== key) {
    setState({ key, from, to, chunks: new Map(), failed: new Set() })
  } else if (state.from !== from || state.to !== to) {
    // Drop chunks the playhead moved away from.
    setState({
      ...state,
      from,
      to,
      chunks: new Map(
        [...state.chunks].filter(([index]) => index >= from && index <= to),
      ),
    })
  }
  // The download loop checks what is already decoded without restarting.
  const settled = useRef<Loaded>(state)
  useEffect(() => {
    settled.current = state
  }, [state])
  // Close the bitmaps of chunks that were dropped, and of all on unmount.
  const kept = useRef<ReadonlyMap<number, ReplayChunk>>(new Map())
  useEffect(() => {
    for (const [index, chunk] of kept.current) {
      if (state.chunks.get(index) !== chunk) releaseChunk(chunk)
    }
    kept.current = state.chunks
  }, [state.chunks])
  useEffect(
    () => () => {
      for (const chunk of kept.current.values()) releaseChunk(chunk)
      kept.current = new Map()
    },
    [],
  )

  useEffect(() => {
    const controller = new AbortController()
    const stopped = () => controller.signal.aborted
    const queue: number[] = []
    for (let distance = 0; distance <= to - from; distance += 1) {
      for (const index of [center + distance, center - distance]) {
        if (index >= from && index <= to && !queue.includes(index))
          queue.push(index)
      }
    }
    const worker = async () => {
      for (
        let index = queue.shift();
        index !== undefined;
        index = queue.shift()
      ) {
        const current = settled.current
        if (stopped()) return
        if (
          current.key === key &&
          (current.chunks.has(index) || current.failed.has(index))
        )
          continue
        const ref = refs[index]
        if (!ref) continue
        try {
          const bytes = await fetchReplayChunk(ref.url, {
            signal: controller.signal,
          })
          const chunk = decodeReplayChunk(bytes)
          if (stopped()) return
          setState((previous) => {
            if (previous.key !== key) return previous
            const chunks = new Map(previous.chunks)
            chunks.set(index, chunk)
            return { ...previous, chunks }
          })
        } catch {
          if (stopped()) return
          setState((previous) => {
            if (previous.key !== key) return previous
            const failed = new Set(previous.failed)
            failed.add(index)
            return { ...previous, failed }
          })
        }
      }
    }
    for (let i = 0; i < Math.min(CONCURRENCY, queue.length); i += 1) {
      void worker()
    }
    return () => {
      controller.abort()
    }
    // refs is captured through key; center only orders the queue.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, from, to])

  return useMemo(() => {
    const loaded =
      state.key === key
        ? state
        : { chunks: new Map<number, ReplayChunk>(), failed: new Set<number>() }
    const chunks = [...loaded.chunks]
      .filter(([index]) => index >= from && index <= to)
      .sort(([a], [b]) => a - b)
      .map(([, chunk]) => chunk)
    // Consecutive undecoded chunks merge into one pending stretch.
    const pending: Span[] = []
    let previous = -2
    spans.forEach((span, index) => {
      const decoded = index >= from && index <= to && loaded.chunks.has(index)
      if (decoded) return
      const last = pending.at(-1)
      if (last && previous === index - 1) last.to = Math.max(last.to, span.to)
      else pending.push({ ...span })
      previous = index
    })
    return {
      chunks,
      pending,
      buffering:
        refs.length > 0 &&
        !loaded.chunks.has(center) &&
        !loaded.failed.has(center),
      failed: loaded.failed.size,
      total: refs.length,
    }
  }, [state, key, from, to, spans, center, refs.length])
}
