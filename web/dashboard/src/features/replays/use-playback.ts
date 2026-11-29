import { useCallback, useEffect, useRef, useState } from "react"
import { skipIdle, type Span } from "./timeline"

export const SPEEDS = [0.5, 1, 2, 4] as const
export type Speed = (typeof SPEEDS)[number]

export type Playback = {
  /** Absolute epoch ms of the playhead. */
  position: number
  playing: boolean
  speed: Speed
  skipInactivity: boolean
  play: () => void
  pause: () => void
  toggle: () => void
  seek: (position: number) => void
  setSpeed: (speed: Speed) => void
  setSkipInactivity: (skip: boolean) => void
}

/**
 * A requestAnimationFrame clock over [startMs, endMs]. With skip inactivity
 * on, the playhead jumps over idle spans.
 */
export function usePlayback({
  startMs,
  endMs,
  idle,
  initial,
}: {
  startMs: number
  endMs: number
  idle: readonly Span[]
  initial?: number
}): Playback {
  const clamp = useCallback(
    (value: number) => Math.min(Math.max(value, startMs), endMs),
    [startMs, endMs],
  )
  const [position, setPositionState] = useState(() => clamp(initial ?? startMs))
  const [playing, setPlaying] = useState(false)
  const [speed, setSpeed] = useState<Speed>(1)
  const [skipInactivity, setSkipInactivity] = useState(true)
  // The animation loop reads the playhead without re-subscribing every frame.
  const positionRef = useRef(position)
  const setPosition = useCallback((value: number) => {
    positionRef.current = value
    setPositionState(value)
  }, [])

  useEffect(() => {
    if (!playing) return
    let frame = 0
    let last = performance.now()
    const tick = (now: number) => {
      const elapsed = Math.min(now - last, 250) * speed
      last = now
      let next = positionRef.current + elapsed
      if (skipInactivity) next = skipIdle(idle, next)
      if (next >= endMs) {
        setPosition(endMs)
        setPlaying(false)
        return
      }
      setPosition(next)
      frame = requestAnimationFrame(tick)
    }
    frame = requestAnimationFrame(tick)
    return () => {
      cancelAnimationFrame(frame)
    }
  }, [playing, speed, skipInactivity, idle, endMs, setPosition])

  const play = useCallback(() => {
    // Playing from the end starts over.
    if (positionRef.current >= endMs) setPosition(startMs)
    setPlaying(true)
  }, [startMs, endMs, setPosition])
  const pause = useCallback(() => {
    setPlaying(false)
  }, [])

  return {
    position,
    playing,
    speed,
    skipInactivity,
    play,
    pause,
    toggle: () => {
      if (playing) pause()
      else play()
    },
    seek: (value) => {
      setPosition(clamp(value))
    },
    setSpeed,
    setSkipInactivity,
  }
}
