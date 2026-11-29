import { SegmentedControl } from "@/components/segmented-control"
import { Button } from "@/components/ui/button"
import {
  prepareCanvas,
  token,
  useElementSize,
  useThemeVersion,
} from "@/lib/canvas"
import type { ReplayEvent } from "@/lib/api/replays"
import { cn } from "@/lib/utils"
import { PauseIcon, PlayIcon, RotateCcwIcon, RotateCwIcon } from "lucide-react"
import { useEffect, useId, useRef } from "react"
import { SPEEDS, type Playback, type Speed } from "./use-playback"
import { activeSpans, formatPlayhead, type Timeline } from "./timeline"

export const SEEK_STEP_MS = 10_000
const TRACK_HEIGHT = 28

const SPEED_OPTIONS = SPEEDS.map((speed) => ({
  value: String(speed) as `${Speed}`,
  label: `${String(speed)}×`,
  title: `${String(speed)} times speed`,
}))

/**
 * The scrubber: a native range input (keyboard and screen reader support)
 * over a canvas with activity, screen changes and event markers.
 */
export function ReplayTimeline({
  timeline,
  events,
  playback,
}: {
  timeline: Timeline
  events: readonly ReplayEvent[]
  playback: Playback
}) {
  const [box, size] = useElementSize<HTMLDivElement>()
  const canvas = useRef<HTMLCanvasElement>(null)
  const theme = useThemeVersion()
  const skipId = useId()
  const { startMs, endMs } = timeline
  const duration = Math.max(1, endMs - startMs)

  useEffect(() => {
    const element = canvas.current
    if (!element || size.width === 0) return
    const context = prepareCanvas(element, size.width, TRACK_HEIGHT)
    if (!context) return
    const x = (t: number) =>
      Math.min(Math.max(((t - startMs) / duration) * size.width, 0), size.width)
    const middle = TRACK_HEIGHT / 2
    context.fillStyle = token("--rule-strong", element)
    context.fillRect(0, middle - 0.5, size.width, 1)
    context.fillStyle = token("--text-subtle", element)
    for (const span of activeSpans(timeline)) {
      context.fillRect(
        x(span.from),
        middle - 3,
        Math.max(1, x(span.to) - x(span.from)),
        6,
      )
    }
    context.fillStyle = token("--accent", element)
    context.fillRect(0, middle - 3, x(playback.position), 6)
    context.fillStyle = token("--ev-screen", element)
    for (const screen of timeline.screens) {
      context.fillRect(Math.round(x(screen.tMs)) - 0.5, 2, 1, 6)
    }
    for (const event of events) {
      const t = Date.parse(event.timestamp)
      context.fillStyle = token(
        event.rage ||
          event.event === "$network_error" ||
          event.type === "network_error"
          ? "--danger"
          : event.type === "track"
            ? "--ev-track"
            : "--ev-autocapture",
        element,
      )
      context.beginPath()
      context.arc(x(t), TRACK_HEIGHT - 5, 2, 0, Math.PI * 2)
      context.fill()
    }
  }, [timeline, events, playback.position, size, theme, startMs, duration])

  const elapsed = playback.position - startMs
  return (
    <div className="border-t border-rule-strong bg-surface px-4 pt-2 pb-3">
      <div ref={box} className="relative h-7">
        <canvas
          ref={canvas}
          aria-hidden="true"
          className="pointer-events-none absolute inset-0 h-7 w-full"
        />
        <input
          type="range"
          aria-label="Playback position"
          aria-valuetext={`${formatPlayhead(elapsed)} of ${formatPlayhead(duration)}`}
          min={startMs}
          max={endMs}
          step={100}
          value={playback.position}
          onChange={(event) => {
            playback.seek(Number(event.target.value))
          }}
          className={cn(
            "absolute inset-0 h-7 w-full cursor-pointer appearance-none bg-transparent",
            "[&::-webkit-slider-thumb]:size-3 [&::-webkit-slider-thumb]:appearance-none [&::-webkit-slider-thumb]:rounded-full [&::-webkit-slider-thumb]:border-2 [&::-webkit-slider-thumb]:border-surface [&::-webkit-slider-thumb]:bg-accent",
            "[&::-moz-range-thumb]:size-3 [&::-moz-range-thumb]:rounded-full [&::-moz-range-thumb]:border-2 [&::-moz-range-thumb]:border-surface [&::-moz-range-thumb]:bg-accent",
          )}
        />
      </div>
      <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-2">
        <Button
          size="icon-sm"
          aria-label={playback.playing ? "Pause" : "Play"}
          aria-keyshortcuts="Space"
          onClick={playback.toggle}
        >
          {playback.playing ? (
            <PauseIcon aria-hidden="true" />
          ) : (
            <PlayIcon aria-hidden="true" />
          )}
        </Button>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label="Back 10 seconds"
          aria-keyshortcuts="ArrowLeft"
          onClick={() => {
            playback.seek(playback.position - SEEK_STEP_MS)
          }}
        >
          <RotateCcwIcon aria-hidden="true" />
        </Button>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label="Forward 10 seconds"
          aria-keyshortcuts="ArrowRight"
          onClick={() => {
            playback.seek(playback.position + SEEK_STEP_MS)
          }}
        >
          <RotateCwIcon aria-hidden="true" />
        </Button>
        <span className="font-mono text-xs tabular-nums">
          {formatPlayhead(elapsed)}
          <span className="text-text-subtle">
            {" "}
            / {formatPlayhead(duration)}
          </span>
        </span>
        <span className="flex-1" />
        <label
          htmlFor={skipId}
          className="inline-flex cursor-pointer items-center gap-2 text-xs text-text-muted"
        >
          <input
            id={skipId}
            type="checkbox"
            className="size-3.5 accent-(--accent)"
            checked={playback.skipInactivity}
            onChange={(event) => {
              playback.setSkipInactivity(event.target.checked)
            }}
          />
          Skip inactivity
        </label>
        <SegmentedControl
          label="Playback speed"
          value={String(playback.speed) as `${Speed}`}
          options={SPEED_OPTIONS}
          onChange={(value) => {
            playback.setSpeed(Number(value) as Speed)
          }}
        />
      </div>
    </div>
  )
}
