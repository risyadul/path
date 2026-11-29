import type { ReplayChunkRef } from "@/lib/api/replays"
import { installApi, type ApiRoutes } from "@/test/api"
import { encodeReplayChunk } from "@/test/replay-encode"
import { frame, replayChunk, SESSION_ID, T0 } from "@/test/replay-fixtures"
import { renderHook, waitFor } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"
import { useReplayChunks } from "./use-replay-chunks"

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

const COUNT = 40
const chunks = Array.from({ length: COUNT }, (_, i) =>
  replayChunk(i, [frame(T0 + i * 10_000 + 100)], {
    start: T0 + i * 10_000,
    end: T0 + i * 10_000 + 9000,
  }),
)
const path = (i: number) =>
  `/projects/p1/replays/${SESSION_ID}/chunks/${String(i)}`
const refs: ReplayChunkRef[] = chunks.map((chunk, index) => ({
  index,
  started_at: new Date(chunk.startedAtMs).toISOString(),
  ended_at: new Date(chunk.endedAtMs).toISOString(),
  byte_size: 1024,
  url: `/api/v1${path(index)}`,
}))
const routes: ApiRoutes = Object.fromEntries(
  chunks.map((chunk, i) => [
    `GET ${path(i)}`,
    () => new Response(encodeReplayChunk(chunk).slice()),
  ]),
)

const fetched = (fetch: ReturnType<typeof installApi>) =>
  fetch.mock.calls
    .map(([input]) => String(input instanceof Request ? input.url : input))
    .map((url) => Number(url.split("/").pop()))
    .sort((a, b) => a - b)

describe("useReplayChunks", () => {
  it("loads only the window around the playhead and drops what it leaves", async () => {
    const fetch = installApi(routes)
    const { result, rerender } = renderHook(
      ({ center }) => useReplayChunks(refs, center),
      { initialProps: { center: 0 } },
    )
    await waitFor(() => {
      expect(result.current.chunks.map((c) => c.chunkIndex)).toEqual([
        0, 1, 2, 3, 4,
      ])
    })
    expect(fetched(fetch)).toEqual([0, 1, 2, 3, 4])
    expect(result.current.buffering).toBe(false)
    // The unloaded rest of the session counts as pending, not idle.
    expect(result.current.pending).toEqual([
      { from: T0 + 50_000, to: T0 + 399_000 },
    ])

    rerender({ center: 30 })
    expect(result.current.buffering).toBe(true)
    await waitFor(() => {
      expect(result.current.chunks.map((c) => c.chunkIndex)).toEqual([
        27, 28, 29, 30, 31, 32, 33, 34,
      ])
    })
    expect(result.current.buffering).toBe(false)
    expect(fetched(fetch)).toEqual([
      0, 1, 2, 3, 4, 27, 28, 29, 30, 31, 32, 33, 34,
    ])
    expect(result.current.total).toBe(COUNT)
  })

  it("counts chunks that fail to load", async () => {
    installApi({
      ...routes,
      [`GET ${path(1)}`]: new Response(null, { status: 404 }),
    })
    const { result } = renderHook(() => useReplayChunks(refs, 0))
    await waitFor(() => {
      expect(result.current.chunks).toHaveLength(4)
    })
    await waitFor(() => {
      expect(result.current.failed).toBe(1)
    })
    expect(result.current.pending).toEqual([
      { from: T0 + 10_000, to: T0 + 19_000 },
      { from: T0 + 50_000, to: T0 + 399_000 },
    ])
  })
})
