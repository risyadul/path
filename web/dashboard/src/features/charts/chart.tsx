import { cn } from "@/lib/utils"
import { useEffect, useRef, useState } from "react"
import type { ChartHandle } from "./runtime"
import { readChartTheme, useThemeKey } from "./theme"
import type { ChartOption, ChartTheme } from "./types"

let runtime: Promise<typeof import("./runtime")> | undefined
const loadRuntime = () => (runtime ??= import("./runtime"))

/**
 * Draws an ECharts option, loading ECharts on first use. The drawing is
 * decorative for assistive technology: `description` summarises it and the
 * screen shows the same numbers in a table.
 */
export function Chart({
  build,
  description,
  className,
}: {
  build: (theme: ChartTheme) => ChartOption
  description: string
  className?: string
}) {
  const containerRef = useRef<HTMLDivElement>(null)
  const handleRef = useRef<ChartHandle | null>(null)
  const [ready, setReady] = useState(false)
  const [failed, setFailed] = useState(false)
  const themeKey = useThemeKey()

  useEffect(() => {
    let disposed = false
    let observer: ResizeObserver | undefined
    loadRuntime().then(
      ({ mountChart }) => {
        const element = containerRef.current
        if (disposed || !element) return
        handleRef.current = mountChart(element)
        observer = new ResizeObserver(() => handleRef.current?.resize())
        observer.observe(element)
        setReady(true)
      },
      () => {
        if (!disposed) setFailed(true)
      },
    )
    return () => {
      disposed = true
      observer?.disconnect()
      handleRef.current?.dispose()
      handleRef.current = null
    }
  }, [])

  useEffect(() => {
    if (!ready) return
    handleRef.current?.update(build(readChartTheme()))
  }, [ready, build, themeKey])

  return (
    <div
      role="img"
      aria-label={description}
      className={cn("relative", className)}
    >
      <div ref={containerRef} aria-hidden="true" className="absolute inset-0" />
      {failed ? (
        <p className="absolute inset-0 grid place-items-center text-xs text-text-muted">
          The chart couldn&apos;t load. The table below has the same numbers.
        </p>
      ) : null}
    </div>
  )
}
