import {
  frameBitmap,
  prepareCanvas,
  token,
  useElementSize,
  useThemeVersion,
} from "@/lib/canvas"
import { TOUCH_PHASE, type Frame } from "@/lib/replay/decode"
import { EyeOffIcon } from "lucide-react"
import { useEffect, useRef, useState } from "react"
import {
  frameAt,
  screenAt,
  touchesNear,
  TOUCH_TRAIL_MS,
  viewportAt,
  type Timeline,
} from "./timeline"

const DEVICE_PADDING = 16
const DEFAULT_VIEWPORT = { widthDp: 360, heightDp: 800 }
const TOUCH_RADIUS = 13

/** The device's size in dp: the viewport record, else the frame's own size. */
function deviceSize(timeline: Timeline, frame: Frame | undefined, t: number) {
  const viewport = viewportAt(timeline, t)
  if (viewport && viewport.widthDp > 0 && viewport.heightDp > 0) {
    return { widthDp: viewport.widthDp, heightDp: viewport.heightDp }
  }
  if (frame && !frame.secure && frame.pxPerDp > 0) {
    return {
      widthDp: frame.widthPx / frame.pxPerDp,
      heightDp: frame.heightPx / frame.pxPerDp,
    }
  }
  return DEFAULT_VIEWPORT
}

/**
 * The replay screen: the masked frame at the playhead, the touch trail on
 * top, and a placeholder while the app showed a secure window.
 */
export function ReplayStage({
  timeline,
  position,
  buffering,
}: {
  timeline: Timeline
  position: number
  buffering: boolean
}) {
  const [box, size] = useElementSize<HTMLDivElement>()
  const canvas = useRef<HTMLCanvasElement>(null)
  const theme = useThemeVersion()
  const frame = frameAt(timeline, position)
  const [bitmap, setBitmap] = useState<{
    frame: Frame
    image: ImageBitmap | null
  } | null>(null)

  useEffect(() => {
    if (!frame) return
    let current = true
    void frameBitmap(frame).then((image) => {
      if (current) setBitmap({ frame, image })
    })
    return () => {
      current = false
    }
  }, [frame])

  useEffect(() => {
    const element = canvas.current
    if (!element || size.width === 0 || size.height === 0) return
    const context = prepareCanvas(element, size.width, size.height)
    if (!context) return
    const device = deviceSize(timeline, frame, position)
    const scale = Math.min(
      (size.width - DEVICE_PADDING * 2) / device.widthDp,
      (size.height - DEVICE_PADDING * 2) / device.heightDp,
    )
    const width = device.widthDp * scale
    const height = device.heightDp * scale
    const left = (size.width - width) / 2
    const top = (size.height - height) / 2

    context.save()
    context.beginPath()
    context.roundRect(left, top, width, height, 10)
    context.fillStyle = token("--surface-raised", element)
    context.fill()
    context.clip()
    // The bitmap of the previous frame stays up while the next one decodes.
    if (frame?.secure) {
      drawSecure(context, element, left, top, width, height)
    } else if (bitmap?.image && bitmap.image.width > 0) {
      // A bitmap whose chunk left the player's window is closed (0×0).
      context.drawImage(bitmap.image, left, top, width, height)
    }
    for (const { touch, age } of touchesNear(timeline, position)) {
      if (touch.phase === TOUCH_PHASE.cancel) continue
      const fade = 1 - age / TOUCH_TRAIL_MS
      const x = left + touch.xDp * scale
      const y = top + touch.yDp * scale
      context.globalAlpha = 0.25 * fade
      context.fillStyle = token("--focus", element)
      context.beginPath()
      context.arc(x, y, TOUCH_RADIUS, 0, Math.PI * 2)
      context.fill()
      context.globalAlpha = fade
      context.lineWidth = 2
      context.strokeStyle = token("--focus", element)
      context.stroke()
    }
    context.restore()
    context.lineWidth = 1
    context.strokeStyle = token("--rule-strong", element)
    context.beginPath()
    context.roundRect(left - 0.5, top - 0.5, width + 1, height + 1, 10)
    context.stroke()
  }, [timeline, frame, bitmap, position, size, theme])

  const screen = screenAt(timeline, position)
  const status = !frame
    ? buffering
      ? "Loading the recording…"
      : "No frame captured yet at this point."
    : frame.secure
      ? "Hidden screen: the app marked this window as private, so nothing was recorded."
      : null

  return (
    <figure className="flex min-h-0 flex-1 flex-col">
      <figcaption className="flex h-8 items-center justify-center gap-2 font-mono text-xs text-text-muted">
        <span className="text-text-subtle">Screen</span>
        <span className="truncate text-text">{screen?.name ?? "—"}</span>
      </figcaption>
      <div ref={box} className="relative min-h-0 flex-1">
        <canvas
          ref={canvas}
          className="absolute inset-0 size-full"
          role="img"
          aria-label={`Replay frame${screen ? ` of ${screen.name}` : ""}`}
        />
        {status ? (
          <p
            role="status"
            className="absolute inset-x-0 bottom-6 mx-auto flex w-fit max-w-[80%] items-center gap-2 rounded-sm border border-rule-strong bg-surface-raised px-3 py-2 text-xs shadow-(--elevation-overlay)"
          >
            {frame?.secure ? (
              <EyeOffIcon aria-hidden="true" className="size-3.5 shrink-0" />
            ) : null}
            {status}
          </p>
        ) : null}
      </div>
    </figure>
  )
}

function drawSecure(
  context: CanvasRenderingContext2D,
  element: Element,
  left: number,
  top: number,
  width: number,
  height: number,
) {
  context.fillStyle = token("--surface-sunken", element)
  context.fillRect(left, top, width, height)
  context.strokeStyle = token("--rule-strong", element)
  context.lineWidth = 1
  for (let offset = -height; offset < width; offset += 14) {
    context.beginPath()
    context.moveTo(left + offset, top + height)
    context.lineTo(left + offset + height, top)
    context.stroke()
  }
}
