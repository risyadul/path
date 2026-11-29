import { Button } from "@/components/ui/button"
import { ResultsError } from "@/features/analysis/analysis-page"
import { formatDateTime, formatNumber } from "@/features/analysis/format"
import { CopyButton } from "@/features/live/copy-button"
import { shortId } from "@/features/live/format"
import { isApiErrorStatus } from "@/lib/api"
import { fetchReplayManifest, type ReplayManifest } from "@/lib/api/replays"
import { useQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { ArrowLeftIcon, ShieldCheckIcon, UserIcon } from "lucide-react"
import { useEffect, useMemo, useState } from "react"
import { ReplayEvents } from "./replay-events"
import { ReplayStage } from "./replay-stage"
import { ReplayTimeline, SEEK_STEP_MS } from "./replay-timeline"
import { buildTimeline, chunkIndexAt, formatPlayhead } from "./timeline"
import { SPEEDS, usePlayback } from "./use-playback"
import { useReplayChunks } from "./use-replay-chunks"

export function PlayerScreen({
  projectId,
  sessionId,
  at,
}: {
  projectId: string
  sessionId: string
  at?: number
}) {
  const manifest = useQuery({
    queryKey: ["replay", projectId, sessionId],
    queryFn: ({ signal }) =>
      fetchReplayManifest(projectId, sessionId, { signal }),
  })

  if (manifest.isPending) {
    return <p className="px-6 py-6 text-text-muted">Loading replay…</p>
  }
  if (manifest.isError) {
    return (
      <div className="px-6 py-6">
        <BackLink />
        {isApiErrorStatus(manifest.error, 404) ? (
          <div className="mt-4 max-w-lg">
            <h1>No replay for this session</h1>
            <p className="mt-1 text-text-muted">
              The session was not recorded, was outside the replay sample, or is
              older than the project&apos;s replay retention.
            </p>
          </div>
        ) : (
          <div className="mt-4">
            <ResultsError
              error={manifest.error}
              onRetry={() => {
                void manifest.refetch()
              }}
            />
          </div>
        )}
      </div>
    )
  }
  return <Player manifest={manifest.data} at={at} />
}

function BackLink() {
  return (
    <Button asChild variant="ghost" size="sm" className="-ml-2">
      <Link to="/replays">
        <ArrowLeftIcon aria-hidden="true" />
        Replays
      </Link>
    </Button>
  )
}

function Player({ manifest, at }: { manifest: ReplayManifest; at?: number }) {
  const { replay } = manifest
  const bounds = useMemo(
    () => ({
      startMs: Date.parse(replay.started_at),
      endMs: Date.parse(replay.ended_at),
    }),
    [replay.started_at, replay.ended_at],
  )
  const chunkStarts = useMemo(
    () =>
      manifest.chunks.map((ref) => ({ startMs: Date.parse(ref.started_at) })),
    [manifest.chunks],
  )
  // The chunk under the playhead; the player keeps a window of chunks around it.
  const [center, setCenter] = useState(() =>
    chunkIndexAt(chunkStarts, at ?? bounds.startMs),
  )
  const load = useReplayChunks(manifest.chunks, center)
  const timeline = useMemo(
    () => buildTimeline(load.chunks, bounds, load.pending),
    [load.chunks, bounds, load.pending],
  )
  const playback = usePlayback({
    startMs: timeline.startMs,
    endMs: timeline.endMs,
    idle: timeline.idle,
    initial: at,
  })
  const playheadChunk = chunkIndexAt(chunkStarts, playback.position)
  if (playheadChunk !== center) setCenter(playheadChunk)
  const buffering = load.buffering

  // Shortcuts work anywhere on the page except while typing or using a
  // control that handles the same keys itself.
  const { toggle, seek, setSpeed, position, speed } = playback
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (
        event.defaultPrevented ||
        event.metaKey ||
        event.ctrlKey ||
        event.altKey
      )
        return
      const target = event.target instanceof Element ? event.target : null
      if (
        target?.closest(
          "input, select, textarea, [role=radiogroup], [contenteditable=true]",
        )
      )
        return
      const speedIndex = SPEEDS.indexOf(speed)
      switch (event.key) {
        case " ":
        case "k":
          if (target?.closest("button, a")) return
          toggle()
          break
        case "ArrowLeft":
        case "j":
          seek(position - SEEK_STEP_MS)
          break
        case "ArrowRight":
        case "l":
          seek(position + SEEK_STEP_MS)
          break
        case "<":
          setSpeed(SPEEDS[Math.max(0, speedIndex - 1)] ?? 1)
          break
        case ">":
          setSpeed(SPEEDS[Math.min(SPEEDS.length - 1, speedIndex + 1)] ?? 1)
          break
        default:
          return
      }
      event.preventDefault()
    }
    window.addEventListener("keydown", onKeyDown)
    return () => {
      window.removeEventListener("keydown", onKeyDown)
    }
  }, [toggle, seek, setSpeed, position, speed])

  const who = replay.user_id ?? `Anonymous ${shortId(replay.person_id)}`
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="border-b border-rule-strong px-6 pt-4 pb-3">
        <BackLink />
        <div className="mt-1 flex flex-wrap items-baseline justify-between gap-x-6 gap-y-2">
          <h1 className="flex items-baseline gap-2">
            Session
            <span className="font-mono text-lg text-text-muted">
              {shortId(replay.session_id)}
            </span>
          </h1>
          <div className="flex items-center gap-2">
            <Button asChild variant="outline" size="sm">
              <Link to="/users/$userId" params={{ userId: replay.person_id }}>
                <UserIcon aria-hidden="true" />
                <span className="max-w-48 truncate font-mono">{who}</span>
              </Link>
            </Button>
            <CopyButton value={window.location.href} label="Copy replay link" />
          </div>
        </div>
        <dl className="mt-3 grid grid-cols-2 gap-x-6 gap-y-1 text-xs sm:grid-cols-3 xl:flex xl:flex-wrap">
          <Meta label="Started" value={formatDateTime(replay.started_at)} />
          <Meta
            label="Length"
            value={formatPlayhead(replay.duration_ms)}
            mono
          />
          <Meta
            label="Screens"
            value={formatNumber(replay.screens.length)}
            mono
          />
          <Meta label="App" value={`v${replay.app_version}`} mono />
          <Meta label="OS" value={`${replay.os_name} ${replay.os_version}`} />
          <Meta label="Device" value={replay.device_model || "—"} />
        </dl>
      </header>
      <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
        <div className="flex min-h-[28rem] min-w-0 flex-1 flex-col bg-surface-sunken">
          <div className="flex items-center justify-between gap-3 px-4 pt-2 text-2xs text-text-muted">
            <span className="inline-flex items-center gap-1">
              <ShieldCheckIcon aria-hidden="true" className="size-3" />
              Masked on the device before upload
            </span>
            <span role="status" className="font-mono">
              {buffering
                ? "Loading the recording at the playhead…"
                : load.failed > 0
                  ? `${String(load.failed)} chunk${load.failed === 1 ? "" : "s"} could not be loaded`
                  : plural(replay.frame_count, "frame")}
            </span>
          </div>
          <ReplayStage
            timeline={timeline}
            position={playback.position}
            buffering={buffering}
          />
          <ReplayTimeline
            timeline={timeline}
            events={manifest.events}
            playback={playback}
          />
        </div>
        <ReplayEvents
          events={manifest.events}
          startMs={timeline.startMs}
          position={playback.position}
          playing={playback.playing}
          truncated={manifest.events_truncated}
          onSeek={(t) => {
            playback.seek(t)
          }}
        />
      </div>
      <p className="sr-only">
        Keyboard: Space plays or pauses, the left and right arrow keys move ten
        seconds, and the less-than and greater-than keys change the speed.
      </p>
    </div>
  )
}

function Meta({
  label,
  value,
  mono,
}: {
  label: string
  value: string
  mono?: boolean
}) {
  return (
    <div className="flex gap-2">
      <dt className="text-text-subtle">{label}</dt>
      <dd className={mono ? "font-mono" : undefined}>{value}</dd>
    </div>
  )
}

function plural(count: number, noun: string) {
  return `${formatNumber(count)} ${noun}${count === 1 ? "" : "s"}`
}
