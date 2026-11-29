import { Wordmark } from "@/components/path-mark"
import { ProjectSwitcher } from "@/components/project-switcher"
import { Button } from "@/components/ui/button"
import { logout } from "@/lib/api/auth"
import { cn } from "@/lib/utils"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { getRouteApi, Link, Outlet, useNavigate } from "@tanstack/react-router"
import { ArrowRightLeftIcon, SettingsIcon } from "lucide-react"
import { toast } from "sonner"

const navigation = [
  { to: "/live", label: "Live" },
  { to: "/insights", label: "Insights" },
  { to: "/funnels", label: "Funnels" },
  { to: "/retention", label: "Retention" },
  { to: "/users", label: "Users" },
  { to: "/replays", label: "Replays" },
  { to: "/heatmaps", label: "Heatmaps" },
  { to: "/data", label: "Data" },
] as const

const appRoute = getRouteApi("/_app")

const navLinkClass = cn(
  "relative grid h-8 grid-cols-[1.5rem_1fr_auto] items-center rounded-sm px-2 whitespace-nowrap text-text-muted",
  "transition-colors duration-(--duration-fast) ease-out hover:bg-surface-hover hover:text-text",
  "aria-[current=page]:font-semibold aria-[current=page]:text-text",
  "lg:aria-[current=page]:before:absolute lg:aria-[current=page]:before:inset-y-1.5 lg:aria-[current=page]:before:-left-2 lg:aria-[current=page]:before:w-0.5 lg:aria-[current=page]:before:bg-accent",
  "max-lg:grid-cols-[auto] max-lg:aria-[current=page]:bg-surface-hover",
)

export function AppShell() {
  const { me, project } = appRoute.useRouteContext()

  return (
    <div className="flex h-full flex-col lg:grid lg:grid-cols-[13.5rem_minmax(0,1fr)]">
      <a
        className="sr-only z-50 rounded-sm bg-accent px-3 py-2 text-accent-foreground focus:not-sr-only focus:fixed focus:top-2 focus:left-2"
        href="#main"
      >
        Skip to content
      </a>
      <header className="flex min-h-0 flex-col border-rule max-lg:border-b lg:border-r">
        <div className="grid gap-3 px-3 pt-3 pb-3 max-lg:grid-cols-[auto_minmax(0,16rem)] max-lg:items-center max-lg:pb-2 lg:border-b lg:border-rule">
          <span className="px-2 py-1">
            <Wordmark />
          </span>
          {project ? (
            <ProjectSwitcher projects={me.projects} current={project} />
          ) : null}
        </div>
        <nav
          aria-label="Dashboard"
          className="flex min-h-0 flex-1 px-2 max-lg:items-start max-lg:gap-px max-lg:overflow-x-auto max-lg:pb-2 lg:flex-col lg:py-3"
        >
          <ol className="flex gap-px lg:flex-col">
            {navigation.map(({ to, label }, index) => (
              <li key={to}>
                <Link
                  to={to}
                  activeOptions={{ includeSearch: false }}
                  className={navLinkClass}
                >
                  <span
                    aria-hidden="true"
                    className="font-mono text-2xs text-text-subtle max-lg:hidden"
                  >
                    {String(index + 1).padStart(2, "0")}
                  </span>
                  {label}
                </Link>
              </li>
            ))}
          </ol>
          <ul className="flex gap-px lg:mt-auto lg:flex-col lg:border-t lg:border-rule lg:pt-2">
            <li>
              <Link
                to="/settings/migration"
                activeOptions={{ includeSearch: false }}
                className={navLinkClass}
              >
                <ArrowRightLeftIcon
                  aria-hidden="true"
                  className="size-3.5 text-text-subtle max-lg:hidden"
                />
                Migration
              </Link>
            </li>
            <li>
              <Link
                to="/settings"
                activeOptions={{ includeSearch: false, exact: true }}
                className={navLinkClass}
              >
                <SettingsIcon
                  aria-hidden="true"
                  className="size-3.5 text-text-subtle max-lg:hidden"
                />
                Settings
              </Link>
            </li>
          </ul>
        </nav>
        <Account email={me.user.email} />
      </header>
      <main
        id="main"
        tabIndex={-1}
        className="flex min-h-0 min-w-0 flex-1 flex-col focus-visible:outline-none"
      >
        {project ? <Outlet /> : <NoProjects />}
      </main>
    </div>
  )
}

function Account({ email }: { email: string }) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const signOut = useMutation({
    mutationFn: logout,
    onSuccess: () => {
      queryClient.clear()
      void navigate({ to: "/login", search: {}, replace: true })
    },
    onError: () => {
      toast.error("Couldn't sign out", {
        description: "Check your connection and try again.",
      })
    },
  })

  return (
    <div className="flex items-center justify-between gap-2 px-4 py-2 text-xs text-text-muted max-lg:py-1 lg:border-t lg:border-rule">
      <span className="truncate font-mono" title={email}>
        {email}
      </span>
      <Button
        variant="ghost"
        size="xs"
        disabled={signOut.isPending}
        onClick={() => {
          signOut.mutate()
        }}
      >
        Sign out
      </Button>
    </div>
  )
}

function NoProjects() {
  return (
    <div className="max-w-md p-6">
      <h1>No projects yet</h1>
      <p className="mt-1 text-text-muted">
        Ask your Path admin to add you to a project. Projects appear here as
        soon as you have access.
      </p>
    </div>
  )
}
