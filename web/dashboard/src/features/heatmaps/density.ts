/*
 * Tap density: each binned point adds a soft disc to an alpha buffer, and
 * the buffer is coloured through a ramp built from design tokens.
 */

export type DensityPoint = { x: number; y: number; count: number }

/** 256 RGBA entries from transparent through the given colours. */
export function buildRamp(
  colors: readonly [number, number, number][],
): Uint8ClampedArray {
  const ramp = new Uint8ClampedArray(256 * 4)
  const stops = colors.length - 1
  for (let i = 0; i < 256; i += 1) {
    const t = i / 255
    const position = t * stops
    const index = Math.min(Math.floor(position), stops - 1)
    const local = position - index
    const from = colors[index] ?? [0, 0, 0]
    const to = colors[index + 1] ?? from
    for (let c = 0; c < 3; c += 1) {
      ramp[i * 4 + c] = Math.round(
        (from[c] ?? 0) + ((to[c] ?? 0) - (from[c] ?? 0)) * local,
      )
    }
    // Faint taps stay see-through so the screen remains readable.
    ramp[i * 4 + 3] = Math.round(Math.min(1, t * 1.6) * 210)
  }
  return ramp
}

/** Reads a CSS colour as RGB through a 1×1 canvas; null without canvas. */
export function cssColorToRgb(color: string): [number, number, number] | null {
  const canvas = document.createElement("canvas")
  canvas.width = 1
  canvas.height = 1
  const context = canvas.getContext("2d", { willReadFrequently: true })
  if (!context) return null
  context.fillStyle = color
  context.fillRect(0, 0, 1, 1)
  const [r = 0, g = 0, b = 0] = context.getImageData(0, 0, 1, 1).data
  return [r, g, b]
}

/** Draws the density of points (already in canvas pixels) into context. */
export function drawDensity(
  context: CanvasRenderingContext2D,
  points: readonly DensityPoint[],
  width: number,
  height: number,
  radius: number,
  ramp: Uint8ClampedArray,
) {
  if (points.length === 0 || width < 1 || height < 1) return
  const buffer = document.createElement("canvas")
  buffer.width = Math.ceil(width)
  buffer.height = Math.ceil(height)
  const alpha = buffer.getContext("2d", { willReadFrequently: true })
  if (!alpha) return
  const max = Math.max(...points.map((point) => point.count))
  for (const point of points) {
    const gradient = alpha.createRadialGradient(
      point.x,
      point.y,
      0,
      point.x,
      point.y,
      radius,
    )
    // Square root keeps a few hot spots from washing out everything else.
    const weight = Math.max(0.08, Math.sqrt(point.count / max))
    gradient.addColorStop(0, `rgba(0,0,0,${String(weight)})`)
    gradient.addColorStop(1, "rgba(0,0,0,0)")
    alpha.fillStyle = gradient
    alpha.fillRect(point.x - radius, point.y - radius, radius * 2, radius * 2)
  }
  const image = alpha.getImageData(0, 0, buffer.width, buffer.height)
  const pixels = image.data
  for (let i = 0; i < pixels.length; i += 4) {
    const level = pixels[i + 3] ?? 0
    if (level === 0) continue
    pixels[i] = ramp[level * 4] ?? 0
    pixels[i + 1] = ramp[level * 4 + 1] ?? 0
    pixels[i + 2] = ramp[level * 4 + 2] ?? 0
    pixels[i + 3] = ramp[level * 4 + 3] ?? 0
  }
  alpha.putImageData(image, 0, 0)
  context.drawImage(buffer, 0, 0, width, height)
}
