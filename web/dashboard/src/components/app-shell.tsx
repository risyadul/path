import { Link, Outlet } from "@tanstack/react-router"

const navigation = [
  { to: "/live", label: "Live" },
  { to: "/insights", label: "Insights" },
  { to: "/funnels", label: "Funnels" },
  { to: "/retention", label: "Retention" },
  { to: "/users", label: "Users" },
  { to: "/replays", label: "Replays" },
  { to: "/heatmaps", label: "Heatmaps" },
  { to: "/data", label: "Data" },
  { to: "/settings", label: "Settings" },
] as const

export function AppShell() {
  return (
    <>
      <header className="border-b border-border p-4">
        <a className="sr-only underline focus:not-sr-only" href="#main">
          Skip to content
        </a>
        <nav aria-label="Dashboard">
          <ul className="flex flex-wrap gap-x-4 gap-y-2">
            {navigation.map(({ label, ...destination }) => (
              <li key={destination.to}>
                <Link
                  {...destination}
                  activeOptions={{ includeSearch: false }}
                  className="underline aria-[current=page]:font-semibold"
                >
                  {label}
                </Link>
              </li>
            ))}
          </ul>
        </nav>
      </header>
      <main id="main" tabIndex={-1} className="p-4">
        <Outlet />
      </main>
    </>
  )
}
