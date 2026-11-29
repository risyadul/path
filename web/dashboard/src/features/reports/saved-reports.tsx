import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { formatDateTime } from "@/features/analysis/format"
import { apiErrorCode, ApiError, isApiErrorStatus } from "@/lib/api"
import { reportQueryOf } from "@/features/query/query-search"
import { ComboboxList, PickerPopover } from "@/features/pickers/combobox"
import {
  createReport,
  fetchReports,
  reportsQueryKey,
  updateReport,
  type ReportKind,
  type SavedReport,
} from "@/lib/api/reports"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { FolderOpenIcon } from "lucide-react"
import { useId, useMemo, useState, type SubmitEvent } from "react"
import { toast } from "sonner"

const MAX_NAME_LENGTH = 120

function saveErrorText(error: unknown): string {
  if (isApiErrorStatus(error, 403)) {
    return "You can open this project's reports but not change them. Ask a project admin for edit access."
  }
  if (apiErrorCode(error) === "report_limit") {
    return "This project already has 1,000 saved reports, the most it can hold. Open an existing report and save your changes to it instead."
  }
  if (error instanceof ApiError && error.details.kind === "http") {
    return "Path couldn't save the report. Try again in a moment."
  }
  return "Check your connection and try again."
}

/** JSON with sorted keys, so stored and current queries compare by content. */
export function stableStringify(value: unknown): string {
  if (Array.isArray(value)) return `[${value.map(stableStringify).join(",")}]`
  if (value !== null && typeof value === "object") {
    const entries = Object.entries(value)
      .filter(([, item]) => item !== undefined)
      .sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
    return `{${entries.map(([key, item]) => `${JSON.stringify(key)}:${stableStringify(item)}`).join(",")}}`
  }
  return JSON.stringify(value)
}

type SearchWithReport = Record<string, unknown> & { report?: string }

function NameDialog({
  open,
  onOpenChange,
  title,
  description,
  initialName,
  pending,
  onSubmit,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  description: string
  initialName: string
  pending: boolean
  onSubmit: (name: string) => void
}) {
  const id = useId()
  const [name, setName] = useState(initialName)
  const submit = (event: SubmitEvent<HTMLFormElement>) => {
    event.preventDefault()
    const trimmed = name.trim()
    if (trimmed !== "") onSubmit(trimmed)
  }
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <form onSubmit={submit} className="grid gap-4">
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription>{description}</DialogDescription>
          </DialogHeader>
          <div className="grid gap-1">
            <label htmlFor={`${id}-name`} className="caps">
              Name
            </label>
            <Input
              id={`${id}-name`}
              required
              autoComplete="off"
              maxLength={MAX_NAME_LENGTH}
              value={name}
              onChange={(event) => {
                setName(event.target.value)
              }}
            />
          </div>
          <DialogFooter>
            <Button
              type="button"
              variant="ghost"
              onClick={() => {
                onOpenChange(false)
              }}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={pending || name.trim() === ""}>
              {pending ? "Saving…" : "Save report"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

/**
 * Open, Save and Save as for an analysis screen. Saving writes the current
 * URL query (without the project) to the project's saved reports; opening
 * one replaces the URL query with the stored one.
 */
export function SavedReports<S extends SearchWithReport>({
  projectId,
  kind,
  search,
  normalize,
  canSave,
  emptyReason,
  onOpen,
}: {
  projectId: string
  kind: ReportKind
  search: S
  /** Validates a stored query the same way the URL is validated. */
  normalize: (query: Record<string, unknown>) => S
  canSave: boolean
  /** Why saving is not possible yet. */
  emptyReason: string
  onOpen: (search: S) => void
}) {
  const queryClient = useQueryClient()
  const [listOpen, setListOpen] = useState(false)
  const [listQuery, setListQuery] = useState("")
  const [dialog, setDialog] = useState<"save" | "save-as" | null>(null)

  const reports = useQuery({
    queryKey: reportsQueryKey(projectId),
    queryFn: ({ signal }) => fetchReports(projectId, { signal }),
    enabled: listOpen || search.report !== undefined,
    staleTime: 30_000,
  })

  const ofKind = useMemo(
    () => (reports.data ?? []).filter((report) => report.kind === kind),
    [reports.data, kind],
  )
  const current = ofKind.find(({ id }) => id === search.report)
  const query = reportQueryOf(search)
  const dirty =
    current !== undefined &&
    stableStringify(reportQueryOf(normalize(current.query))) !==
      stableStringify(query)

  const onSaved = (report: SavedReport, message: string) => {
    queryClient.setQueryData(
      reportsQueryKey(projectId),
      (previous: SavedReport[] | undefined) => [
        report,
        ...(previous ?? []).filter(({ id }) => id !== report.id),
      ],
    )
    void queryClient.invalidateQueries({ queryKey: reportsQueryKey(projectId) })
    setDialog(null)
    toast.success(message)
    onOpen({ ...normalize(report.query), report: report.id })
  }
  const onFailed = (error: unknown) => {
    toast.error("Couldn't save the report", {
      description: saveErrorText(error),
    })
  }

  const create = useMutation({
    mutationFn: (name: string) =>
      createReport(projectId, { name, kind, query }),
    onSuccess: (report) => {
      onSaved(report, `Saved “${report.name}”`)
    },
    onError: onFailed,
  })
  const update = useMutation({
    mutationFn: (report: SavedReport) =>
      updateReport(projectId, report.id, { name: report.name, kind, query }),
    onSuccess: (report) => {
      onSaved(report, "Changes saved")
    },
    onError: onFailed,
  })
  const pending = create.isPending || update.isPending

  const options = useMemo(() => {
    const needle = listQuery.trim().toLowerCase()
    return ofKind
      .filter(({ name }) => name.toLowerCase().includes(needle))
      .map((report) => ({
        id: report.id,
        value: report,
        label: report.name,
        trailing: formatDateTime(report.updated_at),
      }))
  }, [ofKind, listQuery])

  let saveTitle: string | undefined
  if (!canSave) saveTitle = emptyReason
  else if (current && !dirty) saveTitle = "No changes to save"

  return (
    <div className="flex flex-wrap items-center gap-2">
      {current ? (
        <p className="mr-2 flex items-center gap-2 text-xs">
          <span className="caps">Report</span>
          <span className="max-w-60 truncate font-medium">{current.name}</span>
          {dirty ? (
            <span className="inline-flex items-center gap-1 text-text-muted">
              <span
                aria-hidden="true"
                className="size-1.5 rounded-full bg-warning"
              />
              Unsaved changes
            </span>
          ) : null}
        </p>
      ) : null}
      <PickerPopover
        open={listOpen}
        onOpenChange={(next) => {
          setListOpen(next)
          if (!next) setListQuery("")
        }}
        align="end"
        triggerLabel="Open a saved report"
        className="h-8 w-auto border-border"
        content={
          <ComboboxList
            label="Search saved reports"
            placeholder="Search saved reports"
            options={options}
            query={listQuery}
            onQueryChange={setListQuery}
            selectedId={current?.id ?? null}
            loading={reports.isPending}
            error={reports.isError}
            emptyText={
              ofKind.length === 0
                ? "No saved reports yet. Save this one to find it here."
                : "No reports match."
            }
            onSelect={(report) => {
              setListOpen(false)
              setListQuery("")
              onOpen({ ...normalize(report.query), report: report.id })
            }}
          />
        }
      >
        <FolderOpenIcon aria-hidden="true" className="size-4 text-text-muted" />
        Open
      </PickerPopover>
      <Button
        variant="outline"
        disabled={!canSave || pending}
        title={canSave ? undefined : emptyReason}
        onClick={() => {
          setDialog("save-as")
        }}
      >
        Save as…
      </Button>
      <Button
        disabled={!canSave || pending || (current !== undefined && !dirty)}
        title={saveTitle}
        onClick={() => {
          if (current) update.mutate(current)
          else setDialog("save")
        }}
      >
        {current && !dirty ? "Saved" : "Save"}
      </Button>
      <NameDialog
        // A fresh dialog per opening starts from its own suggested name.
        key={dialog ?? "closed"}
        open={dialog !== null}
        onOpenChange={(open) => {
          if (!open) setDialog(null)
        }}
        title={dialog === "save-as" ? "Save as a new report" : "Save report"}
        description="Everyone in this project can open saved reports. Dates like “Last 30 days” stay relative."
        initialName={
          dialog === "save-as" && current ? `${current.name} (copy)` : ""
        }
        pending={create.isPending}
        onSubmit={(name) => {
          create.mutate(name)
        }}
      />
    </div>
  )
}
