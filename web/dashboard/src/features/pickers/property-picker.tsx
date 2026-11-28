import {
  fetchPropertyKeys,
  type PropertyKey,
  type PropertyRef,
} from "@/lib/api/analysis"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"
import { XIcon } from "lucide-react"
import { useQuery } from "@tanstack/react-query"
import { useMemo, useState, type ReactNode } from "react"
import { ComboboxList, PickerPopover, type ComboOption } from "./combobox"
import { propertyId, propertyLabel } from "./property-label"

export function propertyOptions(
  keys: readonly PropertyKey[],
  query: string,
): ComboOption<PropertyRef>[] {
  const needle = query.trim().toLowerCase()
  const options = keys
    .map((key) => ({
      ref: { kind: key.kind, key: key.key },
      label: propertyLabel(key),
    }))
    .filter(
      ({ ref, label }) =>
        needle === "" ||
        label.toLowerCase().includes(needle) ||
        ref.key.toLowerCase().includes(needle),
    )
  // Event properties first, then the device and app columns.
  return [
    ...options.filter(({ ref }) => ref.kind === "property"),
    ...options.filter(({ ref }) => ref.kind === "context"),
  ].map(({ ref, label }) => ({
    id: propertyId(ref),
    value: ref,
    label,
    group: ref.kind === "property" ? "Event properties" : "Device & app",
    trailing: ref.kind === "context" && label !== ref.key ? ref.key : null,
  }))
}

export function usePropertyKeys(
  projectId: string,
  event: string | undefined,
  enabled: boolean,
) {
  return useQuery({
    queryKey: ["property-keys", projectId, event ?? null],
    queryFn: ({ signal }) => fetchPropertyKeys(projectId, { event, signal }),
    enabled,
    staleTime: 5 * 60_000,
  })
}

/** The searchable property list on its own, for use inside other popovers. */
export function PropertyList({
  projectId,
  event,
  value,
  onSelect,
  label,
}: {
  projectId: string
  event?: string
  value: PropertyRef | null
  onSelect: (property: PropertyRef) => void
  label: string
}) {
  const [query, setQuery] = useState("")
  const keys = usePropertyKeys(projectId, event, true)
  const options = useMemo(
    () => propertyOptions(keys.data ?? [], query),
    [keys.data, query],
  )
  return (
    <ComboboxList
      label={label}
      placeholder="Search properties"
      options={options}
      query={query}
      onQueryChange={setQuery}
      selectedId={value ? propertyId(value) : null}
      loading={keys.isPending}
      error={keys.isError}
      emptyText="No properties match."
      onSelect={onSelect}
    />
  )
}

/** Picks an event property or a device/app column. */
export function PropertyPicker({
  projectId,
  event,
  value,
  onChange,
  label,
  placeholder = "Choose a property",
  className,
  children,
}: {
  projectId: string
  event?: string
  value: PropertyRef | null
  onChange: (property: PropertyRef) => void
  label: string
  placeholder?: string
  className?: string
  children?: ReactNode
}) {
  const [open, setOpen] = useState(false)
  return (
    <PickerPopover
      open={open}
      onOpenChange={setOpen}
      triggerLabel={`${label}: ${value ? propertyLabel(value) : "none chosen"}`}
      className={className}
      content={
        <PropertyList
          projectId={projectId}
          event={event}
          value={value}
          label={`Search ${label.toLowerCase()}`}
          onSelect={(property) => {
            onChange(property)
            setOpen(false)
          }}
        />
      }
    >
      {children ?? (
        <span
          className={cn(
            "truncate",
            value ? "font-mono text-xs font-medium" : "text-text-subtle",
          )}
        >
          {value ? propertyLabel(value) : placeholder}
        </span>
      )}
    </PickerPopover>
  )
}

/** "Break down by" picker with a remove button once a property is chosen. */
export function BreakdownPicker({
  projectId,
  event,
  value,
  onChange,
}: {
  projectId: string
  event?: string
  value: PropertyRef | undefined
  onChange: (breakdown: PropertyRef | undefined) => void
}) {
  return (
    <div className="flex items-center gap-2">
      <PropertyPicker
        projectId={projectId}
        event={event}
        label="Break down by"
        placeholder="Break down by property"
        value={value ?? null}
        onChange={onChange}
      />
      {value ? (
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label="Remove breakdown"
          title="Remove breakdown"
          onClick={() => {
            onChange(undefined)
          }}
        >
          <XIcon />
        </Button>
      ) : null}
    </div>
  )
}
