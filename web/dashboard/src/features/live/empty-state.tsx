import { CopyButton } from "./copy-button"

const INSTALL_SNIPPET = `// app/build.gradle.kts
implementation("dev.path:path-android:1.0.0")`

const TRACK_SNIPPET = `Path.start(this, writeKey = "YOUR_WRITE_KEY")
Path.optIn()
Path.track("Signed Up", mapOf("plan" to "free"))`

function Snippet({ code, label }: { code: string; label: string }) {
  return (
    <div className="relative mt-2">
      <pre className="overflow-auto rounded-sm border border-rule bg-surface-sunken px-4 py-3 pr-10 font-mono text-xs leading-5">
        {code}
      </pre>
      <span className="absolute top-2 right-2">
        <CopyButton value={code} label={label} />
      </span>
    </div>
  )
}

export function LiveEmptyState() {
  return (
    <section
      aria-labelledby="live-empty-title"
      className="w-full max-w-[34rem] px-6 py-12 lg:mx-auto"
    >
      <h2 id="live-empty-title" className="text-md font-semibold">
        No events yet — send one from the SDK
      </h2>
      <p className="mt-1 mb-6 text-text-muted">
        Events show up here a couple of seconds after your app sends them.
      </p>
      <ol className="grid gap-5">
        <li className="grid grid-cols-[1.5rem_1fr] gap-2">
          <span
            aria-hidden="true"
            className="font-mono text-2xs leading-5 text-text-subtle"
          >
            01
          </span>
          <div className="min-w-0">
            <strong className="font-medium">Add Path to your app</strong>
            <Snippet code={INSTALL_SNIPPET} label="Copy install snippet" />
          </div>
        </li>
        <li className="grid grid-cols-[1.5rem_1fr] gap-2">
          <span
            aria-hidden="true"
            className="font-mono text-2xs leading-5 text-text-subtle"
          >
            02
          </span>
          <div className="min-w-0">
            <strong className="font-medium">
              Start it with your write key and send an event
            </strong>
            <Snippet code={TRACK_SNIPPET} label="Copy start snippet" />
            <p className="mt-2 text-xs text-text-muted">
              Find the write key in Settings.
            </p>
          </div>
        </li>
      </ol>
      <p className="mt-6 flex items-center gap-2 text-xs text-text-muted">
        <span
          aria-hidden="true"
          className="animate-live-pulse size-1.5 rounded-full bg-live"
        />
        Waiting for the first event…
      </p>
    </section>
  )
}
