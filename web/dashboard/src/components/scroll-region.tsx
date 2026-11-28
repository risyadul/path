import { cn } from "@/lib/utils"
import type { ReactNode } from "react"

/**
 * A horizontally scrollable, labelled region. It takes focus so keyboard
 * users can scroll wide tables (WCAG 2.1.1, axe `scrollable-region-focusable`).
 */
export function ScrollRegion({
  label,
  className,
  children,
}: {
  label: string
  className?: string
  children: ReactNode
}) {
  return (
    <div
      role="region"
      aria-label={label}
      // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- scrollable content must be reachable by keyboard.
      tabIndex={0}
      className={cn(
        "overflow-x-auto focus-visible:outline-offset-0",
        className,
      )}
    >
      {children}
    </div>
  )
}
