import {
  frameBitmap,
  prepareCanvas,
  token,
  useElementSize,
  useThemeVersion,
} from "@/lib/canvas"
import type { Heatmap, HeatmapElement } from "@/lib/api/heatmaps"
import type { Frame } from "@/lib/replay/decode"
import { ImageOffIcon } from "lucide-react"
import { useEffect, useRef, useState } from "react"
import { buildRamp, cssColorToRgb, drawDensity } from "./density"

const PADDING = 16
const FALLBACK = { widthDp: 360, heightDp: 800 }
const RADIUS_DP = 22

/** The screen's size in dp: the frame, else the most common viewport, else the elements' extent. */
export function screenSize(heatmap: Heatmap, frame: Frame | null) {
  if (frame && !frame.secure && frame.pxPerDp > 0) {
    return {
      widthDp: frame.widthPx / frame.pxPerDp,
      heightDp: frame.heightPx / frame.pxPerDp,
    }
  }
  if (
    heatmap.viewport &&
    heatmap.viewport.width_dp > 0 &&
    heatmap.viewport.height_dp > 0
  ) {
    return {
      widthDp: heatmap.viewport.width_dp,
      heightDp: heatmap.viewport.height_dp,
    }
  }
  let widthDp = 0
  let heightDp = 0
  for (const element of heatmap.elements) {
    if (!element.bounds) continue
    widthDp = Math.max(widthDp, element.bounds.x + element.bounds.w)
    heightDp = Math.max(heightDp, element.bounds.y + element.bounds.h)
  }
  for (const point of heatmap.points) {
    widthDp = Math.max(widthDp, point.x_dp)
    heightDp = Math.max(heightDp, point.y_dp)
  }
  return widthDp > 0 && heightDp > 0 ? { widthDp, heightDp } : FALLBACK
}

/**
 * The screen with its tap density on top. Without a replay frame of the
 * screen the background is a wireframe of the tapped elements.
 */
export function HeatmapStage({
  heatmap,
  frame,
  frameState,
  highlighted,
}: {
  heatmap: Heatmap
  frame: Frame | null
  frameState: "loading" | "ready" | "missing"
  highlighted: HeatmapElement | null
}) {
  const [box, size] = useElementSize<HTMLDivElement>()
  const canvas = useRef<HTMLCanvasElement>(null)
  const theme = useThemeVersion()
  const [bitmap, setBitmap] = useState<ImageBitmap | null>(null)

  useEffect(() => {
    if (!frame) return
    let current = true
    void frameBitmap(frame).then((image) => {
      if (current) setBitmap(image)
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
    const screen = screenSize(heatmap, frame)
    const scale = Math.min(
      (size.width - PADDING * 2) / screen.widthDp,
      (size.height - PADDING * 2) / screen.heightDp,
    )
    const width = screen.widthDp * scale
    const height = screen.heightDp * scale
    const left = Math.round((size.width - width) / 2)
    const top = Math.round((size.height - height) / 2)

    context.save()
    context.translate(left, top)
    context.beginPath()
    context.roundRect(0, 0, width, height, 10)
    context.fillStyle = token("--surface-raised", element)
    context.fill()
    context.clip()
    if (bitmap && frame) {
      context.drawImage(bitmap, 0, 0, width, height)
      // Dim the screenshot a little so the density reads in both themes.
      context.fillStyle = token("--surface", element)
      context.globalAlpha = 0.35
      context.fillRect(0, 0, width, height)
      context.globalAlpha = 1
    } else {
      context.strokeStyle = token("--rule-strong", element)
      context.lineWidth = 1
      context.setLineDash([3, 3])
      for (const item of heatmap.elements) {
        if (!item.bounds) continue
        context.strokeRect(
          item.bounds.x * scale + 0.5,
          item.bounds.y * scale + 0.5,
          item.bounds.w * scale,
          item.bounds.h * scale,
        )
      }
      context.setLineDash([])
    }
    const colors = (["--chart-1", "--chart-2", "--danger"] as const)
      .map((name) => cssColorToRgb(token(name, element)))
      .filter((rgb) => rgb !== null)
    if (colors.length === 3) {
      drawDensity(
        context,
        heatmap.points.map((point) => ({
          x: point.x_dp * scale,
          y: point.y_dp * scale,
          count: point.count,
        })),
        width,
        height,
        Math.max(8, RADIUS_DP * scale),
        buildRamp(colors),
      )
    }
    if (highlighted?.bounds) {
      context.strokeStyle = token("--focus", element)
      context.lineWidth = 2
      context.strokeRect(
        highlighted.bounds.x * scale,
        highlighted.bounds.y * scale,
        highlighted.bounds.w * scale,
        highlighted.bounds.h * scale,
      )
    }
    context.restore()
    context.strokeStyle = token("--rule-strong", element)
    context.lineWidth = 1
    context.beginPath()
    context.roundRect(left - 0.5, top - 0.5, width + 1, height + 1, 10)
    context.stroke()
  }, [heatmap, frame, bitmap, highlighted, size, theme])

  return (
    <div ref={box} className="relative min-h-[24rem] flex-1">
      <canvas
        ref={canvas}
        className="absolute inset-0 size-full"
        role="img"
        aria-label={`Tap density on ${heatmap.screen_name}: ${String(heatmap.points.length)} tapped spots`}
      />
      {frameState === "missing" ? (
        <p className="absolute inset-x-0 bottom-4 mx-auto flex w-fit max-w-[85%] items-center gap-2 rounded-sm border border-rule-strong bg-surface-raised px-3 py-2 text-xs shadow-(--elevation-overlay)">
          <ImageOffIcon
            aria-hidden="true"
            className="size-3.5 shrink-0 text-text-muted"
          />
          No replay frame of this screen yet. Outlines show where tapped
          elements sit.
        </p>
      ) : null}
    </div>
  )
}
