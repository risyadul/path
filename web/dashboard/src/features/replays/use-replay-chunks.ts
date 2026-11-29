import { fetchReplayChunk, type ReplayChunkRef } from "@/lib/api/replays"
import { decodeReplayChunk, type ReplayChunk } from "@/lib/replay/decode"
import { useEffect, useState } from "react"

/** Chunks download a few at a time, in order, so playback can start early. */
const CONCURRENCY = 4

export type ChunkLoad = {
  /** Decoded chunks in index order; missing ones are still loading or failed. */
  chunks: readonly ReplayChunk[]
  loaded: number
  failed: number
  total: number
}

/** Downloads and decodes every chunk of a manifest. */
export function useReplayChunks(refs: readonly ReplayChunkRef[]): ChunkLoad {
  const key = refs.map((ref) => ref.url).join("\n")
  const [state, setState] = useState<{
    key: string
    chunks: (ReplayChunk | undefined)[]
    failed: number
  }>({ key, chunks: [], failed: 0 })
  if (state.key !== key) setState({ key, chunks: [], failed: 0 })

  useEffect(() => {
    const controller = new AbortController()
    // A function, so each check reads the signal again after an await.
    const stopped = () => controller.signal.aborted
    let next = 0
    const worker = async () => {
      while (next < refs.length && !stopped()) {
        const index = next
        next += 1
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
            const chunks = previous.chunks.slice()
            chunks[index] = chunk
            return { ...previous, chunks }
          })
        } catch {
          if (stopped()) return
          setState((previous) =>
            previous.key === key
              ? { ...previous, failed: previous.failed + 1 }
              : previous,
          )
        }
      }
    }
    for (let i = 0; i < Math.min(CONCURRENCY, refs.length); i += 1) {
      void worker()
    }
    return () => {
      controller.abort()
    }
    // refs is captured through key.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])

  const chunks = state.chunks.filter((chunk) => chunk !== undefined)
  return {
    chunks,
    loaded: chunks.length,
    failed: state.failed,
    total: refs.length,
  }
}
