import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { formatDateTime, formatNumber } from "@/features/analysis/format"
import { useDebouncedValue } from "@/hooks/use-debounced-value"
import { ApiError, apiErrorCode, isApiErrorStatus } from "@/lib/api"
import {
  createDefinedEvent,
  deleteDefinedEvent,
  previewDefinedEvent,
  updateDefinedEvent,
  type DefinedEvent,
  type DefinedEventInput,
  type DefinedRule,
  type PreviewSample,
} from "@/lib/api/defined-events"
import { cn } from "@/lib/utils"
import {
  keepPreviousData,
  skipToken,
  useMutation,
  useQuery,
} from "@tanstack/react-query"
import { useId, useState, type SubmitEvent } from "react"
import { ConditionBuilder } from "./condition-builder"
import { PreviewChart } from "./preview-chart"
import { emptyRule, isComplete } from "./rule"

const PREVIEW_DEBOUNCE_MS = 400
const MAX_NAME_LENGTH = 200
const MAX_DESCRIPTION_LENGTH = 1000

export type DrawerTarget =
  | { mode: "edit"; event: DefinedEvent }
  | { mode: "new"; name?: string; rule?: DefinedRule }

function saveErrorMessage(error: unknown): string {
  if (isApiErrorStatus(error, 403)) {
    return "You can preview rules in this project but not save them. Ask a project admin for edit access."
  }
  const code = apiErrorCode(error)
  if (code === "name_taken")
    return "Another defined event already has this name."
  if (code === "defined_event_limit")
    return "This project already holds 1,000 defined events."
  return "Couldn't save. Check your connection and try again."
}

/** The API's message for an invalid rule, when it sent one. */
function invalidMessage(error: unknown): string | null {
  if (!(error instanceof ApiError) || error.details.kind !== "http") return null
  if (apiErrorCode(error) !== "invalid_request") return null
  const { body } = error.details
  if (typeof body === "object" && body !== null && "message" in body) {
    return typeof body.message === "string" ? body.message : null
  }
  return null
}

function SampleTable({ samples }: { samples: readonly PreviewSample[] }) {
  return (
    <div className="overflow-x-auto">
      <table className="w-full min-w-[34rem] text-left text-xs">
        <caption className="sr-only">Newest matching events</caption>
        <thead>
          <tr className="border-b border-rule-strong">
            <th scope="col" className="caps py-1 pr-3 font-normal">
              Time
            </th>
            <th scope="col" className="caps py-1 pr-3 font-normal">
              Screen
            </th>
            <th scope="col" className="caps py-1 pr-3 font-normal">
              Target text
            </th>
            <th scope="col" className="caps py-1 font-normal">
              Selector
            </th>
          </tr>
        </thead>
        <tbody>
          {samples.map((sample) => (
            <tr
              key={sample.event_id}
              className="border-b border-rule align-top"
            >
              <td className="py-1.5 pr-3 whitespace-nowrap text-text-muted">
                {formatDateTime(sample.timestamp)}
              </td>
              <td className="py-1.5 pr-3">{sample.screen_name || "—"}</td>
              <td className="py-1.5 pr-3">
                {sample.target_text ?? (
                  <span className="text-text-subtle">{sample.event}</span>
                )}
              </td>
              <td className="py-1.5 font-mono text-2xs [overflow-wrap:anywhere] text-text-muted">
                {sample.selector || sample.path_id || "—"}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function RulePreview({
  projectId,
  rule,
}: {
  projectId: string
  rule: DefinedRule
}) {
  const debounced = useDebouncedValue(rule, PREVIEW_DEBOUNCE_MS)
  const ready = isComplete(debounced)
  const preview = useQuery({
    queryKey: ["defined-preview", projectId, debounced],
    queryFn: ready
      ? ({ signal }) => previewDefinedEvent(projectId, debounced, signal)
      : skipToken,
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  })

  let body
  if (!ready) {
    body = (
      <p className="text-xs text-text-muted">
        Fill in every condition to see which events match.
      </p>
    )
  } else if (preview.isError) {
    body = (
      <p role="alert" className="text-xs text-danger">
        {invalidMessage(preview.error) ??
          "Couldn't load the preview. Check your connection and try again."}
      </p>
    )
  } else if (!preview.data) {
    body = <p className="text-xs text-text-muted">Counting matches…</p>
  } else {
    const { total, days, samples } = preview.data
    body = (
      <div className="grid gap-3">
        <p className="flex items-baseline gap-2">
          <span className="font-mono text-xl font-medium tabular-nums">
            {formatNumber(total)}
          </span>
          <span className="text-xs text-text-muted">
            matching {total === 1 ? "event" : "events"} in the last 30 days
          </span>
        </p>
        <PreviewChart days={days} />
        {samples.length > 0 ? (
          <SampleTable samples={samples} />
        ) : (
          <p className="text-xs text-text-muted">
            Nothing matched. Loosen a condition, or check the screen name and
            selector against a tap in Live.
          </p>
        )}
      </div>
    )
  }

  return (
    <section
      aria-labelledby="rule-preview-heading"
      aria-busy={preview.isFetching || undefined}
      className="grid gap-2"
    >
      <div className="flex items-center justify-between border-b border-rule-strong pb-1">
        <h3 id="rule-preview-heading" className="caps">
          Preview
        </h3>
        {preview.isFetching ? (
          <span className="font-mono text-2xs text-text-subtle">updating…</span>
        ) : null}
      </div>
      {body}
    </section>
  )
}

/**
 * Side sheet for creating or editing a defined event: name, condition
 * builder and a live preview of what the rule matches before it is saved.
 * Viewers can build and preview rules but not save them.
 */
export function DefinitionDrawer({
  projectId,
  target,
  canWrite,
  onClose,
  onSaved,
}: {
  projectId: string
  target: DrawerTarget | null
  canWrite: boolean
  onClose: () => void
  onSaved: (event: DefinedEvent | null) => void
}) {
  return (
    <Dialog
      open={target !== null}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <DialogContent
        className={cn(
          "top-0 right-0 left-auto h-dvh max-h-dvh w-full max-w-full translate-x-0 translate-y-0 grid-rows-[auto_minmax(0,1fr)] gap-0 rounded-none border-l border-rule-strong p-0 sm:max-w-2xl",
          "data-[state=closed]:zoom-out-100 data-[state=closed]:slide-out-to-right data-[state=open]:zoom-in-100 data-[state=open]:slide-in-from-right",
        )}
      >
        {target ? (
          <DrawerForm
            // A new target starts a fresh form.
            key={target.mode === "edit" ? target.event.id : "new"}
            projectId={projectId}
            target={target}
            canWrite={canWrite}
            onClose={onClose}
            onSaved={onSaved}
          />
        ) : null}
      </DialogContent>
    </Dialog>
  )
}

function DrawerForm({
  projectId,
  target,
  canWrite,
  onClose,
  onSaved,
}: {
  projectId: string
  target: DrawerTarget
  canWrite: boolean
  onClose: () => void
  onSaved: (event: DefinedEvent | null) => void
}) {
  const id = useId()
  const editing = target.mode === "edit" ? target.event : null
  const [name, setName] = useState(
    editing?.name ?? (target.mode === "new" ? (target.name ?? "") : ""),
  )
  const [description, setDescription] = useState(editing?.description ?? "")
  const [rule, setRule] = useState<DefinedRule>(
    editing?.rule ??
      (target.mode === "new" ? target.rule : undefined) ??
      emptyRule(),
  )
  const [confirmDelete, setConfirmDelete] = useState(false)

  const save = useMutation({
    mutationFn: (input: DefinedEventInput) =>
      editing
        ? updateDefinedEvent(projectId, editing.id, input)
        : createDefinedEvent(projectId, input),
    onSuccess: (saved) => {
      onSaved(saved)
    },
  })
  const remove = useMutation({
    mutationFn: () => deleteDefinedEvent(projectId, editing?.id ?? ""),
    onSuccess: () => {
      onSaved(null)
    },
  })

  const complete = isComplete(rule) && name.trim() !== ""
  const submit = (event: SubmitEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!canWrite || !complete) return
    save.mutate({
      name: name.trim(),
      description: description.trim(),
      rule: {
        ...rule,
        conditions: rule.conditions.map((c) => ({
          ...c,
          value: c.value.trim(),
        })),
      },
    })
  }
  const error = save.error ?? remove.error

  return (
    <form onSubmit={submit} className="contents">
      <header className="flex items-start justify-between gap-4 border-b border-rule-strong px-6 pt-5 pb-4 pr-12">
        <div>
          <DialogTitle className="text-lg">
            {editing ? "Edit defined event" : "New defined event"}
          </DialogTitle>
          <DialogDescription className="mt-1 text-xs text-text-muted">
            A rule over captured taps and screens. It applies to every stored
            event, including ones captured before you save it.
          </DialogDescription>
        </div>
      </header>
      <div className="grid min-h-0 grid-rows-[minmax(0,1fr)_auto]">
        <div className="grid content-start gap-6 overflow-y-auto px-6 py-5">
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="grid gap-1">
              <label htmlFor={`${id}-name`} className="caps">
                Name
              </label>
              <Input
                id={`${id}-name`}
                required
                autoComplete="off"
                maxLength={MAX_NAME_LENGTH}
                readOnly={!canWrite}
                placeholder="Pickup tapped"
                value={name}
                onChange={(event) => {
                  setName(event.target.value)
                }}
              />
            </div>
            <div className="grid gap-1">
              <label htmlFor={`${id}-description`} className="caps">
                Description <span className="normal-case">(optional)</span>
              </label>
              <Input
                id={`${id}-description`}
                autoComplete="off"
                maxLength={MAX_DESCRIPTION_LENGTH}
                readOnly={!canWrite}
                placeholder="The pickup card on Home"
                value={description}
                onChange={(event) => {
                  setDescription(event.target.value)
                }}
              />
            </div>
          </div>
          <section aria-labelledby={`${id}-rule`} className="grid gap-2">
            <h3
              id={`${id}-rule`}
              className="caps border-b border-rule-strong pb-1"
            >
              Rule
            </h3>
            <ConditionBuilder rule={rule} onChange={setRule} readOnly={false} />
          </section>
          <RulePreview projectId={projectId} rule={rule} />
        </div>
        <footer className="flex flex-wrap items-center gap-2 border-t border-rule-strong bg-surface px-6 py-3">
          {editing && canWrite ? (
            confirmDelete ? (
              <span className="flex items-center gap-2 text-xs">
                <span>Delete for everyone? Reports using it stop working.</span>
                <Button
                  variant="destructive"
                  size="sm"
                  disabled={remove.isPending}
                  onClick={() => {
                    remove.mutate()
                  }}
                >
                  {remove.isPending ? "Deleting…" : "Delete"}
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    setConfirmDelete(false)
                  }}
                >
                  Keep
                </Button>
              </span>
            ) : (
              <Button
                variant="ghost"
                size="sm"
                className="text-danger hover:text-danger"
                onClick={() => {
                  setConfirmDelete(true)
                }}
              >
                Delete
              </Button>
            )
          ) : null}
          <div className="ml-auto flex items-center gap-2">
            {!canWrite ? (
              <span className="text-xs text-text-muted">
                Viewers can preview rules but not save them.
              </span>
            ) : null}
            <Button variant="ghost" onClick={onClose}>
              {canWrite ? "Cancel" : "Close"}
            </Button>
            {canWrite ? (
              <Button type="submit" disabled={!complete || save.isPending}>
                {save.isPending
                  ? "Saving…"
                  : editing
                    ? "Save changes"
                    : "Save defined event"}
              </Button>
            ) : null}
          </div>
          {error ? (
            <p role="alert" className="basis-full text-xs text-danger">
              {invalidMessage(error) ?? saveErrorMessage(error)}
            </p>
          ) : null}
        </footer>
      </div>
    </form>
  )
}
