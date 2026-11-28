import type { EventType } from "@/lib/api/schemas"
import { cn } from "@/lib/utils"
import type { CSSProperties } from "react"

export const EVENT_TYPE_LABELS: Record<EventType, string> = {
  track: "Track",
  screen: "Screen",
  autocapture: "Tap",
  identify: "Identify",
  alias: "Alias",
  network_error: "Network error",
}

const cssName = (type: EventType) => type.replace("_", "-")

/** CSS variables for the type's colour and tint, for `var(--type-color)`. */
export function eventTypeStyle(type: EventType): CSSProperties {
  return {
    "--type-color": `var(--ev-${cssName(type)})`,
    "--type-tint": `var(--ev-${cssName(type)}-tint)`,
  } as CSSProperties
}

/** Shape as well as colour, so the type reads without colour vision. */
const swatchShape: Record<EventType, string> = {
  track: "rounded-[1px] bg-(--type-color)",
  screen: "border-2 border-(--type-color)",
  autocapture: "rounded-full bg-(--type-color)",
  identify: "rotate-45 scale-[0.85] bg-(--type-color)",
  alias: "rotate-45 scale-[0.85] border-2 border-(--type-color)",
  network_error:
    "bg-(--type-color) [clip-path:polygon(50%_0,100%_100%,0_100%)] w-[9px]",
}

export function EventTypeSwatch({
  type,
  className,
}: {
  type: EventType
  className?: string
}) {
  return (
    <i
      aria-hidden="true"
      style={eventTypeStyle(type)}
      className={cn(
        "inline-block size-2 shrink-0",
        swatchShape[type],
        className,
      )}
    />
  )
}

export function EventTypeTag({ type }: { type: EventType }) {
  return (
    <span
      style={eventTypeStyle(type)}
      className="inline-flex items-center gap-1.5 text-xs font-medium text-(--type-color)"
    >
      <EventTypeSwatch type={type} />
      {EVENT_TYPE_LABELS[type]}
    </span>
  )
}
