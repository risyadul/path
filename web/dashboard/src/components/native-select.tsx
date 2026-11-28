import { cn } from "@/lib/utils"
import { ChevronDownIcon } from "lucide-react"
import type * as React from "react"

/** A native `<select>` styled like Path inputs: full keyboard and screen reader support for free. */
export function NativeSelect({
  className,
  ...props
}: React.ComponentProps<"select">) {
  return (
    <span className={cn("relative inline-flex", className)}>
      <select
        className="h-8 w-full min-w-0 cursor-pointer appearance-none rounded-sm border border-border bg-surface-raised pr-7 pl-2.5 text-sm transition-[border-color] duration-(--duration-fast) ease-out hover:border-text-muted focus-visible:border-focus focus-visible:outline-offset-0 disabled:cursor-not-allowed disabled:opacity-50"
        {...props}
      />
      <ChevronDownIcon
        aria-hidden="true"
        className="pointer-events-none absolute top-1/2 right-2 size-3.5 -translate-y-1/2 text-text-muted"
      />
    </span>
  )
}
