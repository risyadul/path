import { cn } from "@/lib/utils"
import { useRef, type KeyboardEvent, type ReactNode } from "react"

const ARROW_STEPS: Partial<Record<string, number>> = {
  ArrowRight: 1,
  ArrowDown: 1,
  ArrowLeft: -1,
  ArrowUp: -1,
}

export type SegmentOption<T extends string> = {
  value: T
  label: ReactNode
  /** Accessible name when the visible label is abbreviated. */
  title?: string
  disabled?: boolean
  /** Why the option is unavailable, shown on hover and read with the option. */
  disabledReason?: string
}

/**
 * A single-choice row of buttons (ARIA radio group with roving focus).
 * Arrow keys move and select, like native radios.
 */
export function SegmentedControl<T extends string>({
  label,
  value,
  options,
  onChange,
  className,
}: {
  label: string
  value: T | null
  options: readonly SegmentOption<T>[]
  onChange: (value: T) => void
  className?: string
}) {
  const refs = useRef<(HTMLButtonElement | null)[]>([])
  const enabled = options.filter((option) => !option.disabled)
  const focusable =
    enabled.find((option) => option.value === value)?.value ?? enabled[0]?.value

  const onKeyDown = (
    event: KeyboardEvent<HTMLButtonElement>,
    index: number,
  ) => {
    const step = ARROW_STEPS[event.key] ?? 0
    if (step === 0) return
    event.preventDefault()
    for (let offset = 1; offset <= options.length; offset += 1) {
      const next = (index + step * offset + options.length) % options.length
      const option = options[next]
      if (option && !option.disabled) {
        onChange(option.value)
        refs.current[next]?.focus()
        return
      }
    }
  }

  return (
    <div
      role="radiogroup"
      aria-label={label}
      className={cn(
        "inline-flex h-7 items-stretch gap-px rounded-sm border border-rule-strong bg-surface-sunken p-0.5",
        className,
      )}
    >
      {options.map((option, index) => {
        const checked = option.value === value
        return (
          <button
            key={option.value}
            ref={(element) => {
              refs.current[index] = element
            }}
            type="button"
            role="radio"
            aria-checked={checked}
            aria-label={
              option.disabled && option.disabledReason
                ? `${option.title ?? (typeof option.label === "string" ? option.label : "")} (${option.disabledReason})`
                : option.title
            }
            title={option.disabledReason ?? option.title}
            aria-disabled={option.disabled || undefined}
            tabIndex={option.value === focusable ? 0 : -1}
            onClick={() => {
              if (!option.disabled) onChange(option.value)
            }}
            onKeyDown={(event) => {
              onKeyDown(event, index)
            }}
            className={cn(
              "inline-flex cursor-pointer items-center rounded-xs px-2 text-xs whitespace-nowrap text-text-muted",
              "transition-colors duration-(--duration-fast) ease-out hover:text-text focus-visible:outline-offset-0",
              checked &&
                "bg-surface-raised font-medium text-text shadow-[0_0_0_1px_var(--rule-strong)]",
              option.disabled &&
                "cursor-not-allowed text-text-subtle line-through decoration-rule-strong hover:text-text-subtle",
            )}
          >
            {option.label}
          </button>
        )
      })}
    </div>
  )
}
