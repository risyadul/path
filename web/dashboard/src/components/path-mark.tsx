export function PathMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 20 20" aria-hidden="true" className={className}>
      <circle cx="4" cy="15" r="2.5" fill="currentColor" />
      <circle cx="16" cy="5" r="2.5" fill="currentColor" />
      <path
        d="M4 15C4 8 16 12 16 5"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.6"
      />
    </svg>
  )
}

export function Wordmark() {
  return (
    <span className="flex items-center gap-2 text-md font-semibold tracking-tight">
      <PathMark className="size-5" />
      Path
    </span>
  )
}
