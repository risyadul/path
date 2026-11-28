import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover"
import { cn } from "@/lib/utils"
import { ChevronDownIcon, SearchIcon } from "lucide-react"
import {
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from "react"

export type ComboOption<T> = {
  id: string
  value: T
  label: string
  group?: string
  leading?: ReactNode
  trailing?: ReactNode
}

type ComboboxListProps<T> = {
  /** Accessible name of the search box and the list. */
  label: string
  placeholder: string
  options: readonly ComboOption<T>[]
  query: string
  onQueryChange: (query: string) => void
  onSelect: (value: T) => void
  selectedId?: string | null
  loading?: boolean
  error?: boolean
  emptyText: string
}

function groupOptions<T>(options: readonly ComboOption<T>[]) {
  const groups: { name: string | undefined; options: ComboOption<T>[] }[] = []
  for (const option of options) {
    const last = groups.at(-1)
    if (last && last.name === option.group) last.options.push(option)
    else groups.push({ name: option.group, options: [option] })
  }
  return groups
}

/**
 * A search box that filters a list (ARIA 1.2 combobox with a listbox).
 * Focus stays in the box; Up/Down move the highlight, Enter picks it,
 * Escape closes the surrounding popover.
 */
export function ComboboxList<T>({
  label,
  placeholder,
  options,
  query,
  onQueryChange,
  onSelect,
  selectedId,
  loading = false,
  error = false,
  emptyText,
}: ComboboxListProps<T>) {
  const listId = useId()
  const [activeId, setActiveId] = useState<string | null>(null)
  const listRef = useRef<HTMLDivElement>(null)

  const active =
    options.find(({ id }) => id === activeId) ??
    options.find(({ id }) => id === selectedId) ??
    options[0]
  const domId = (id: string) => `${listId}-${id.replace(/[^\w-]/g, "_")}`

  useEffect(() => {
    if (!active) return
    listRef.current
      ?.querySelector(`#${CSS.escape(domId(active.id))}`)
      ?.scrollIntoView({ block: "nearest" })
    // domId only depends on listId, which never changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [active])

  const groups = useMemo(() => groupOptions(options), [options])

  const move = (step: number) => {
    if (options.length === 0) return
    const index = active ? options.indexOf(active) : -1
    const next = options[(index + step + options.length) % options.length]
    if (next) setActiveId(next.id)
  }

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "ArrowDown") {
      event.preventDefault()
      move(1)
    } else if (event.key === "ArrowUp") {
      event.preventDefault()
      move(-1)
    } else if (event.key === "PageDown" || event.key === "PageUp") {
      event.preventDefault()
      move(event.key === "PageDown" ? 8 : -8)
    } else if (event.key === "Enter") {
      event.preventDefault()
      if (active) onSelect(active.value)
    }
  }

  let status = `${String(options.length)} ${options.length === 1 ? "result" : "results"}`
  if (loading) status = "Loading…"
  else if (error) status = "Couldn't load the list. Close and try again."
  else if (options.length === 0) status = emptyText

  return (
    <div className="flex min-h-0 flex-col">
      <div className="relative border-b border-rule">
        <SearchIcon
          aria-hidden="true"
          className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-text-muted"
        />
        <input
          role="combobox"
          aria-label={label}
          aria-expanded="true"
          aria-controls={listId}
          aria-autocomplete="list"
          aria-activedescendant={active ? domId(active.id) : undefined}
          autoComplete="off"
          spellCheck={false}
          placeholder={placeholder}
          value={query}
          onChange={(event) => {
            setActiveId(null)
            onQueryChange(event.target.value)
          }}
          onKeyDown={onKeyDown}
          className="h-9 w-full bg-transparent pr-3 pl-8 text-sm outline-none placeholder:text-text-subtle"
        />
      </div>
      <div
        ref={listRef}
        id={listId}
        role="listbox"
        aria-label={label}
        aria-busy={loading || undefined}
        className="max-h-72 overflow-y-auto overscroll-contain p-1"
      >
        {groups.map((group) => (
          <OptionGroup
            key={group.name ?? ""}
            name={group.name}
            idPrefix={listId}
          >
            {group.options.map((option) => {
              const isActive = option.id === active?.id
              return (
                // Focus stays in the search box (aria-activedescendant), so
                // options are clicked but never focused; Enter picks them.
                // eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/interactive-supports-focus
                <div
                  key={option.id}
                  id={domId(option.id)}
                  role="option"
                  aria-selected={option.id === selectedId}
                  data-active={isActive || undefined}
                  onPointerMove={() => {
                    if (!isActive) setActiveId(option.id)
                  }}
                  onPointerDown={(event) => {
                    // Keep focus in the search box.
                    event.preventDefault()
                  }}
                  onClick={() => {
                    onSelect(option.value)
                  }}
                  className={cn(
                    "grid h-7 cursor-pointer grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-2 rounded-xs px-2 text-sm",
                    "data-active:bg-surface-hover aria-selected:font-medium",
                  )}
                >
                  <span className="flex w-3 justify-center">
                    {option.leading}
                  </span>
                  <span className="truncate">{option.label}</span>
                  <span className="font-mono text-2xs text-text-muted tabular-nums">
                    {option.trailing}
                  </span>
                </div>
              )
            })}
          </OptionGroup>
        ))}
      </div>
      <p
        role="status"
        className={cn(
          "border-t border-rule px-3 py-1.5 text-xs text-text-muted",
          error && "text-danger",
        )}
      >
        {status}
      </p>
    </div>
  )
}

function OptionGroup({
  name,
  idPrefix,
  children,
}: {
  name: string | undefined
  idPrefix: string
  children: ReactNode
}) {
  const headingId = `${idPrefix}-group-${(name ?? "").replace(/\W/g, "_")}`
  if (!name) return <>{children}</>
  return (
    <div role="group" aria-labelledby={headingId} className="pb-1">
      <div
        id={headingId}
        role="presentation"
        className="caps px-2 pt-1.5 pb-1 text-text-subtle"
      >
        {name}
      </div>
      {children}
    </div>
  )
}

export const pickerTriggerClass = cn(
  "group inline-flex h-8 w-full min-w-0 cursor-pointer items-center gap-2 rounded-sm border border-border bg-surface-raised px-2.5 text-left text-sm",
  "transition-colors duration-(--duration-fast) ease-out hover:border-text-muted hover:bg-surface-hover data-[state=open]:border-text-muted",
)

/** A field-like button that opens a searchable list in a popover. */
export function PickerPopover({
  triggerLabel,
  children,
  open,
  onOpenChange,
  content,
  className,
  align = "start",
}: {
  /** Accessible name of the trigger, including the current value. */
  triggerLabel: string
  children: ReactNode
  open: boolean
  onOpenChange: (open: boolean) => void
  content: ReactNode
  className?: string
  align?: "start" | "end"
}) {
  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger
        aria-label={triggerLabel}
        className={cn(pickerTriggerClass, className)}
      >
        <span className="flex min-w-0 flex-1 items-center gap-2 truncate">
          {children}
        </span>
        <ChevronDownIcon
          aria-hidden="true"
          className="size-3.5 shrink-0 text-text-muted transition-transform duration-(--duration-fast) group-data-[state=open]:rotate-180"
        />
      </PopoverTrigger>
      <PopoverContent
        align={align}
        className="w-80 overflow-hidden p-0"
        onOpenAutoFocus={(event) => {
          event.preventDefault()
          const target = event.currentTarget
          if (target instanceof HTMLElement) {
            target.querySelector<HTMLInputElement>("[role=combobox]")?.focus()
          }
        }}
      >
        {content}
      </PopoverContent>
    </Popover>
  )
}
