import { NativeSelect } from "@/components/native-select"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { ResultsError } from "@/features/analysis/analysis-page"
import { formatDateTime } from "@/features/analysis/format"
import { apiErrorCode, ApiError } from "@/lib/api"
import {
  fetchSettings,
  MASK_MATCH_KEYS,
  REPLAY_QUALITIES,
  saveSettings,
  settingsQueryKey,
  type MaskMatchKey,
  type ProjectSettings,
  type ProjectSettingsInput,
  type ReplayQuality,
} from "@/lib/api/settings"
import { cn } from "@/lib/utils"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { PlusIcon, Trash2Icon } from "lucide-react"
import { useId, useState, type ReactNode, type SubmitEvent } from "react"
import { toast } from "sonner"

const MATCH_LABELS: Record<MaskMatchKey, string> = {
  path_id: "Path ID",
  selector: "Selector",
  class: "Class",
}

const QUALITY_LABELS: Record<ReplayQuality, string> = {
  low: "Low",
  medium: "Medium",
  high: "High",
}

type RuleDraft = {
  key: MaskMatchKey
  value: string
  action: "mask" | "unmask"
  /**
   * Further criteria of a rule saved elsewhere (the API allows several per
   * rule). They are kept as they are: dropping one would widen the rule.
   */
  others: Partial<Record<MaskMatchKey, string>>
}

/** The editable form state; numbers stay strings while the user types. */
type Draft = {
  enabled: boolean
  samplePercent: string
  maxFps: string
  qualityWifi: ReplayQuality
  qualityCellular: ReplayQuality
  cellularAllowed: boolean
  retentionDays: string
  killSwitch: boolean
  blockedVersions: string
  rules: RuleDraft[]
}

export function toDraft(settings: ProjectSettings): Draft {
  return {
    enabled: settings.replay.enabled,
    samplePercent: String(
      Math.round(settings.replay.sample_rate * 10000) / 100,
    ),
    maxFps: String(settings.replay.max_fps),
    qualityWifi: settings.replay.quality_wifi,
    qualityCellular: settings.replay.quality_cellular,
    cellularAllowed: settings.replay.cellular_allowed,
    retentionDays: String(settings.replay.retention_days),
    killSwitch: settings.kill_switch,
    blockedVersions: settings.blocked_app_versions.join("\n"),
    rules: settings.masking_rules.map((rule) => {
      // The editor edits one criterion per rule, the common case.
      const key =
        MASK_MATCH_KEYS.find((name) => rule.match[name] !== undefined) ??
        "path_id"
      const others: Partial<Record<MaskMatchKey, string>> = {}
      for (const name of MASK_MATCH_KEYS) {
        const value = rule.match[name]
        if (name !== key && value !== undefined) others[name] = value
      }
      return { key, value: rule.match[key] ?? "", action: rule.action, others }
    }),
  }
}

/** Turns the form into an API body, or explains the first problem. */
export function fromDraft(draft: Draft): ProjectSettingsInput | string {
  const percent = Number(draft.samplePercent)
  if (
    draft.samplePercent.trim() === "" ||
    !Number.isFinite(percent) ||
    percent < 0 ||
    percent > 100
  ) {
    return "Sample rate must be a percentage from 0 to 100."
  }
  const retention = Number(draft.retentionDays)
  if (!Number.isInteger(retention) || retention < 1 || retention > 365) {
    return "Retention must be a whole number of days from 1 to 365."
  }
  const versions = [
    ...new Set(
      draft.blockedVersions
        .split(/[\n,]/)
        .map((value) => value.trim())
        .filter(Boolean),
    ),
  ]
  if (versions.some((value) => value.length > 255) || versions.length > 500) {
    return "Block at most 500 app versions of up to 255 characters each."
  }
  const rules = draft.rules.map((rule) => ({
    ...rule,
    value: rule.value.trim(),
  }))
  if (rules.some((rule) => rule.value === "" || rule.value.length > 255)) {
    return "Every masking rule needs a value of up to 255 characters."
  }
  return {
    replay: {
      enabled: draft.enabled,
      sample_rate: Math.round(percent * 100) / 10000,
      max_fps: Number(draft.maxFps),
      quality_wifi: draft.qualityWifi,
      quality_cellular: draft.qualityCellular,
      cellular_allowed: draft.cellularAllowed,
      retention_days: retention,
    },
    masking_rules: rules.map((rule) => ({
      match: { ...rule.others, [rule.key]: rule.value },
      action: rule.action,
    })),
    blocked_app_versions: versions,
    kill_switch: draft.killSwitch,
  }
}

export function SettingsScreen({
  projectId,
  projectName,
  canEdit,
}: {
  projectId: string
  projectName: string
  canEdit: boolean
}) {
  const settings = useQuery({
    queryKey: settingsQueryKey(projectId),
    queryFn: ({ signal }) => fetchSettings(projectId, { signal }),
  })
  return (
    <div className="min-h-0 flex-1 overflow-auto">
      <header className="px-6 pt-6 pb-4">
        <h1>Settings</h1>
        <p className="mt-1 text-text-muted">
          Replay and privacy for{" "}
          <span className="font-medium text-text">{projectName}</span>. SDKs
          pick up changes within a minute.
        </p>
      </header>
      {settings.isError ? (
        <div className="px-6">
          <ResultsError
            error={settings.error}
            onRetry={() => {
              void settings.refetch()
            }}
          />
        </div>
      ) : settings.isPending ? (
        <p className="px-6 text-text-muted">Loading settings…</p>
      ) : (
        <SettingsForm
          key={settings.data.updated_at ?? "defaults"}
          projectId={projectId}
          settings={settings.data}
          canEdit={canEdit}
        />
      )}
    </div>
  )
}

function SettingsForm({
  projectId,
  settings,
  canEdit,
}: {
  projectId: string
  settings: ProjectSettings
  canEdit: boolean
}) {
  const queryClient = useQueryClient()
  const [draft, setDraft] = useState(() => toDraft(settings))
  const [problem, setProblem] = useState<string | null>(null)
  const [conflict, setConflict] = useState(false)
  const update = (patch: Partial<Draft>) => {
    setDraft((previous) => ({ ...previous, ...patch }))
    setProblem(null)
  }
  const save = useMutation({
    mutationFn: (body: ProjectSettingsInput) =>
      saveSettings(projectId, body, settings.updated_at),
    onSuccess: (saved) => {
      queryClient.setQueryData(settingsQueryKey(projectId), saved)
      toast.success("Settings saved", {
        description: "SDKs pick up the change within a minute.",
      })
    },
    onError: (error) => {
      if (apiErrorCode(error) === "settings_conflict") {
        setConflict(true)
        setProblem(
          "Someone else saved these settings after you opened them. Reload to see their changes, then make yours again.",
        )
        return
      }
      setProblem(
        apiErrorCode(error) === "forbidden"
          ? "Only project owners and admins can change settings."
          : error instanceof ApiError &&
              error.details.kind === "http" &&
              error.details.status === 400
            ? "The server rejected these settings. Check the values and try again."
            : "Couldn't save. Check your connection and try again.",
      )
    },
  })
  const onSubmit = (event: SubmitEvent<HTMLFormElement>) => {
    event.preventDefault()
    const body = fromDraft(draft)
    if (typeof body === "string") {
      setProblem(body)
      return
    }
    save.mutate(body)
  }
  const ids = {
    sample: useId(),
    fps: useId(),
    wifi: useId(),
    cellular: useId(),
    retention: useId(),
    versions: useId(),
  }

  return (
    <form
      onSubmit={onSubmit}
      className="max-w-3xl px-6 pb-10"
      aria-describedby={problem ? "settings-problem" : undefined}
    >
      {!canEdit ? (
        <p
          role="note"
          className="mb-4 rounded-sm border border-rule bg-surface-sunken px-4 py-3 text-xs text-text-muted"
        >
          You can view these settings. Only project owners and admins can change
          them.
        </p>
      ) : null}
      <fieldset disabled={!canEdit || save.isPending} className="grid gap-8">
        <Section
          title="Session replay"
          description="Masked screenshots, touches and screen changes, recorded only on sampled sessions of people who opted in."
        >
          <Toggle
            label="Record replays"
            hint="Off by default. SDKs start recording on their next config fetch."
            checked={draft.enabled}
            onChange={(enabled) => {
              update({ enabled })
            }}
          />
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              id={ids.sample}
              label="Sessions recorded"
              hint="Sticky per session, the same on Android and iOS."
            >
              <div className="relative">
                <Input
                  id={ids.sample}
                  inputMode="decimal"
                  className="pr-8 font-mono"
                  value={draft.samplePercent}
                  onChange={(event) => {
                    update({ samplePercent: event.target.value })
                  }}
                />
                <span
                  aria-hidden="true"
                  className="pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-xs text-text-muted"
                >
                  %
                </span>
              </div>
            </Field>
            <Field
              id={ids.fps}
              label="Frames per second, at most"
              hint="Frames are only taken when the screen changed and the app is idle."
            >
              <NativeSelect
                id={ids.fps}
                value={draft.maxFps}
                onChange={(event) => {
                  update({ maxFps: event.target.value })
                }}
              >
                {[1, 2, 3, 4, 5].map((fps) => (
                  <option key={fps} value={String(fps)}>
                    {fps}
                  </option>
                ))}
              </NativeSelect>
            </Field>
            <Field id={ids.wifi} label="Image quality on Wi-Fi">
              <QualitySelect
                id={ids.wifi}
                value={draft.qualityWifi}
                onChange={(qualityWifi) => {
                  update({ qualityWifi })
                }}
              />
            </Field>
            <Field id={ids.cellular} label="Image quality on cellular">
              <QualitySelect
                id={ids.cellular}
                value={draft.qualityCellular}
                onChange={(qualityCellular) => {
                  update({ qualityCellular })
                }}
              />
            </Field>
          </div>
          <Toggle
            label="Upload on cellular data"
            hint="Off: replay waits for Wi-Fi. Analytics events always upload."
            checked={draft.cellularAllowed}
            onChange={(cellularAllowed) => {
              update({ cellularAllowed })
            }}
          />
          <Field
            id={ids.retention}
            label="Keep replays for"
            hint="Older recordings are hidden at once and deleted within an hour."
          >
            <div className="relative w-40">
              <Input
                id={ids.retention}
                inputMode="numeric"
                className="pr-12 font-mono"
                value={draft.retentionDays}
                onChange={(event) => {
                  update({ retentionDays: event.target.value })
                }}
              />
              <span
                aria-hidden="true"
                className="pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-xs text-text-muted"
              >
                days
              </span>
            </div>
          </Field>
        </Section>

        <Section
          title="Masking"
          description="Text, inputs and images are masked on the device by default; secure and password inputs always are. Rules apply to elements that match exactly."
        >
          {draft.rules.length === 0 ? (
            <p className="text-xs text-text-muted">
              No rules: everything sensitive stays masked.
            </p>
          ) : (
            <ol className="grid gap-2" aria-label="Masking rules">
              {draft.rules.map((rule, index) => (
                <li
                  key={index}
                  className="grid grid-cols-[7.5rem_minmax(0,1fr)_7rem_auto] items-center gap-2"
                >
                  <NativeSelect
                    aria-label={`Rule ${String(index + 1)} matches`}
                    value={rule.key}
                    onChange={(event) => {
                      const key =
                        MASK_MATCH_KEYS.find(
                          (name) => name === event.target.value,
                        ) ?? "path_id"
                      update({
                        rules: draft.rules.map((r, i) =>
                          i === index ? { ...r, key } : r,
                        ),
                      })
                    }}
                  >
                    {MASK_MATCH_KEYS.map((key) => (
                      <option key={key} value={key}>
                        {MATCH_LABELS[key]}
                      </option>
                    ))}
                  </NativeSelect>
                  <Input
                    aria-label={`Rule ${String(index + 1)} value`}
                    className="font-mono text-xs md:text-xs"
                    maxLength={255}
                    placeholder={
                      rule.key === "selector"
                        ? "LinearLayout>ImageView#banner"
                        : rule.key === "class"
                          ? "ImageView"
                          : "promo_banner"
                    }
                    value={rule.value}
                    onChange={(event) => {
                      update({
                        rules: draft.rules.map((r, i) =>
                          i === index ? { ...r, value: event.target.value } : r,
                        ),
                      })
                    }}
                  />
                  <NativeSelect
                    aria-label={`Rule ${String(index + 1)} action`}
                    value={rule.action}
                    onChange={(event) => {
                      const action =
                        event.target.value === "unmask" ? "unmask" : "mask"
                      update({
                        rules: draft.rules.map((r, i) =>
                          i === index ? { ...r, action } : r,
                        ),
                      })
                    }}
                  >
                    <option value="mask">Mask</option>
                    <option value="unmask">Show</option>
                  </NativeSelect>
                  {Object.keys(rule.others).length > 0 ? (
                    <p className="col-span-3 col-start-1 row-start-2 font-mono text-2xs text-text-muted">
                      Also requires{" "}
                      {Object.entries(rule.others)
                        .map(
                          ([name, value]) =>
                            `${MATCH_LABELS[name as MaskMatchKey]} ${value}`,
                        )
                        .join(", ")}
                    </p>
                  ) : null}
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    aria-label={`Remove rule ${String(index + 1)}`}
                    onClick={() => {
                      update({
                        rules: draft.rules.filter((_, i) => i !== index),
                      })
                    }}
                  >
                    <Trash2Icon aria-hidden="true" />
                  </Button>
                </li>
              ))}
            </ol>
          )}
          <div>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={draft.rules.length >= 200}
              onClick={() => {
                update({
                  rules: [
                    ...draft.rules,
                    { key: "path_id", value: "", action: "unmask", others: {} },
                  ],
                })
              }}
            >
              <PlusIcon aria-hidden="true" />
              Add rule
            </Button>
          </div>
        </Section>

        <Section
          title="Remote switches"
          description="For emergencies: stop SDKs without shipping an app update."
        >
          <Field
            id={ids.versions}
            label="Blocked app versions"
            hint="One per line. These versions send nothing."
          >
            <textarea
              id={ids.versions}
              rows={3}
              className="w-full rounded-sm border border-border bg-surface-raised px-3 py-2 font-mono text-xs focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-focus disabled:opacity-60"
              value={draft.blockedVersions}
              onChange={(event) => {
                update({ blockedVersions: event.target.value })
              }}
            />
          </Field>
          <Toggle
            label="Kill switch"
            hint="Stops every SDK of this project from sending events and replay."
            danger
            checked={draft.killSwitch}
            onChange={(killSwitch) => {
              update({ killSwitch })
            }}
          />
        </Section>
      </fieldset>
      <div className="sticky bottom-0 mt-8 flex flex-wrap items-center gap-3 border-t border-rule bg-surface py-3">
        <Button type="submit" disabled={!canEdit || save.isPending}>
          {save.isPending ? "Saving…" : "Save settings"}
        </Button>
        {conflict ? (
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              void queryClient.invalidateQueries({
                queryKey: settingsQueryKey(projectId),
              })
            }}
          >
            Reload settings
          </Button>
        ) : null}
        {problem ? (
          <p id="settings-problem" role="alert" className="text-sm text-danger">
            {problem}
          </p>
        ) : settings.updated_at ? (
          <p className="text-xs text-text-muted">
            Last saved {formatDateTime(settings.updated_at)}
          </p>
        ) : (
          <p className="text-xs text-text-muted">Defaults: never saved</p>
        )}
      </div>
    </form>
  )
}

function Section({
  title,
  description,
  children,
}: {
  title: string
  description: string
  children: ReactNode
}) {
  const id = useId()
  return (
    <section
      aria-labelledby={id}
      className="grid gap-4 border-t border-rule-strong pt-5 md:grid-cols-[13rem_minmax(0,1fr)] md:gap-8"
    >
      <div>
        <h2 id={id} className="text-md font-semibold">
          {title}
        </h2>
        <p className="mt-1 text-xs text-text-muted">{description}</p>
      </div>
      <div className="grid content-start gap-4">{children}</div>
    </section>
  )
}

function Field({
  id,
  label,
  hint,
  children,
}: {
  id: string
  label: string
  hint?: string
  children: ReactNode
}) {
  return (
    <div className="grid content-start gap-1.5">
      <label htmlFor={id} className="text-sm font-medium">
        {label}
      </label>
      {children}
      {hint ? <p className="text-xs text-text-muted">{hint}</p> : null}
    </div>
  )
}

function Toggle({
  label,
  hint,
  checked,
  danger,
  onChange,
}: {
  label: string
  hint: string
  checked: boolean
  danger?: boolean
  onChange: (checked: boolean) => void
}) {
  const id = useId()
  return (
    <div className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-x-3">
      <input
        id={id}
        type="checkbox"
        role="switch"
        aria-describedby={`${id}-hint`}
        checked={checked}
        onChange={(event) => {
          onChange(event.target.checked)
        }}
        className={cn(
          "relative mt-0.5 h-4 w-7 cursor-pointer appearance-none rounded-full border border-border bg-surface-sunken transition-colors duration-(--duration-fast)",
          "before:absolute before:top-0.5 before:left-0.5 before:size-2.5 before:rounded-full before:bg-text-muted before:transition-transform before:duration-(--duration-fast)",
          "checked:before:translate-x-3 checked:before:bg-accent-foreground disabled:cursor-not-allowed disabled:opacity-60",
          danger
            ? "checked:border-danger checked:bg-danger"
            : "checked:border-accent checked:bg-accent",
        )}
      />
      <label
        htmlFor={id}
        className={cn(
          "text-sm font-medium",
          danger && checked && "text-danger",
        )}
      >
        {label}
      </label>
      <p id={`${id}-hint`} className="col-start-2 text-xs text-text-muted">
        {hint}
      </p>
    </div>
  )
}

function QualitySelect({
  id,
  value,
  onChange,
}: {
  id: string
  value: ReplayQuality
  onChange: (value: ReplayQuality) => void
}) {
  return (
    <NativeSelect
      id={id}
      value={value}
      onChange={(event) => {
        onChange(
          REPLAY_QUALITIES.find((quality) => quality === event.target.value) ??
            "low",
        )
      }}
    >
      {REPLAY_QUALITIES.map((quality) => (
        <option key={quality} value={quality}>
          {QUALITY_LABELS[quality]}
        </option>
      ))}
    </NativeSelect>
  )
}
