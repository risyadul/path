import { IMAGE_FORMAT, type Frame } from "@/lib/replay/decode"
import { useEffect, useRef, useState } from "react"

/** A design token's current value (theme aware), for canvas drawing. */
export function token(name: `--${string}`, element?: Element | null): string {
  return getComputedStyle(element ?? document.documentElement)
    .getPropertyValue(name)
    .trim()
}

/**
 * Sizes a canvas's backing store to its CSS box times the device pixel
 * ratio and returns a context scaled to CSS pixels, or null without canvas.
 */
export function prepareCanvas(
  canvas: HTMLCanvasElement,
  width: number,
  height: number,
): CanvasRenderingContext2D | null {
  const ratio = window.devicePixelRatio || 1
  const pixelWidth = Math.max(1, Math.round(width * ratio))
  const pixelHeight = Math.max(1, Math.round(height * ratio))
  if (canvas.width !== pixelWidth) canvas.width = pixelWidth
  if (canvas.height !== pixelHeight) canvas.height = pixelHeight
  const context = canvas.getContext("2d")
  if (!context) return null
  context.setTransform(ratio, 0, 0, ratio, 0, 0)
  context.clearRect(0, 0, width, height)
  return context
}

/** The CSS size of an element, following resizes. */
export function useElementSize<T extends HTMLElement>() {
  const ref = useRef<T>(null)
  const [size, setSize] = useState({ width: 0, height: 0 })
  useEffect(() => {
    const element = ref.current
    if (!element) return
    const measure = () => {
      const { width, height } = element.getBoundingClientRect()
      setSize((previous) =>
        previous.width === width && previous.height === height
          ? previous
          : { width, height },
      )
    }
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(element)
    return () => {
      observer.disconnect()
    }
  }, [])
  return [ref, size] as const
}

/** Theme changes repaint canvases: their colours come from tokens. */
export function useThemeVersion() {
  const [version, setVersion] = useState(0)
  useEffect(() => {
    const bump = () => {
      setVersion((value) => value + 1)
    }
    const media = window.matchMedia("(prefers-color-scheme: dark)")
    media.addEventListener("change", bump)
    const observer = new MutationObserver(bump)
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["data-theme", "class"],
    })
    return () => {
      media.removeEventListener("change", bump)
      observer.disconnect()
    }
  }, [])
  return version
}

const MIME: Record<number, string> = {
  [IMAGE_FORMAT.webp]: "image/webp",
  [IMAGE_FORMAT.jpeg]: "image/jpeg",
}

const MAX_DECODED = 48
const decoded = new Map<Frame, Promise<ImageBitmap | null>>()

/** Closes the cached bitmaps of frames whose chunk the player dropped. */
export function releaseFrameBitmaps(frames: Iterable<Frame>) {
  for (const frame of frames) {
    const cached = decoded.get(frame)
    if (!cached) continue
    decoded.delete(frame)
    void cached.then((bitmap) => bitmap?.close())
  }
}

/**
 * Decodes a frame's image to an ImageBitmap, keeping the most recent ones.
 * Drawing bitmaps on a canvas needs no image URL, so the CSP stays strict.
 */
export function frameBitmap(frame: Frame): Promise<ImageBitmap | null> {
  const cached = decoded.get(frame)
  if (cached) {
    decoded.delete(frame)
    decoded.set(frame, cached)
    return cached
  }
  const type = MIME[frame.format]
  const promise =
    frame.secure || !type || typeof createImageBitmap !== "function"
      ? Promise.resolve(null)
      : createImageBitmap(new Blob([frame.image.slice()], { type })).catch(
          () => null,
        )
  decoded.set(frame, promise)
  while (decoded.size > MAX_DECODED) {
    const [oldest, evicted] = decoded.entries().next().value ?? []
    if (!oldest || !evicted) break
    decoded.delete(oldest)
    void evicted.then((bitmap) => bitmap?.close())
  }
  return promise
}
