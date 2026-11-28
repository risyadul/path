import { AppShell } from "@/components/app-shell"
import { Button } from "@/components/ui/button"
import { isApiErrorStatus } from "@/lib/api"
import { fetchMe, meQueryOptions } from "@/lib/api/auth"
import {
  createFileRoute,
  defaultStringifySearch,
  redirect,
  retainSearchParams,
  useRouter,
} from "@tanstack/react-router"

type AppSearch = { project?: string }

export const Route = createFileRoute("/_app")({
  validateSearch: (search: Record<string, unknown>): AppSearch => ({
    project:
      typeof search.project === "string" && search.project !== ""
        ? search.project
        : undefined,
  }),
  search: { middlewares: [retainSearchParams(["project"])] },
  beforeLoad: async ({ context: { queryClient }, location, search }) => {
    let me
    try {
      // Reuse the cached user when there is one; a later 401 from any request
      // sends the user to sign-in through the unauthorized handler.
      me = await queryClient.query({
        ...meQueryOptions,
        queryFn: ({ signal }) => fetchMe({ signal, onUnauthorized: "throw" }),
        staleTime: "static",
      })
    } catch (error) {
      if (isApiErrorStatus(error, 401)) {
        // eslint-disable-next-line @typescript-eslint/only-throw-error -- TanStack Router redirects are Response objects.
        throw redirect({
          to: "/login",
          search: { redirect: location.href },
          replace: true,
        })
      }
      throw error
    }

    const project =
      me.projects.find(({ id }) => id === search.project) ?? me.projects[0]
    if (project && project.id !== search.project) {
      const nextSearch: Record<string, unknown> = {
        ...location.search,
        project: project.id,
      }
      // eslint-disable-next-line @typescript-eslint/only-throw-error -- TanStack Router redirects are Response objects.
      throw redirect({
        href: location.pathname + defaultStringifySearch(nextSearch),
        replace: true,
      })
    }

    return { me, project }
  },
  component: AppShell,
  errorComponent: AppError,
})

function AppError() {
  const router = useRouter()
  return (
    <main
      id="main"
      tabIndex={-1}
      className="grid min-h-full place-items-center p-8"
    >
      <div role="alert" className="max-w-sm">
        <h1>Can&apos;t reach Path</h1>
        <p className="mt-1 mb-4 text-text-muted">
          Check your connection, then try again. If this keeps happening, the
          Path server may be down.
        </p>
        <Button onClick={() => void router.invalidate()}>Try again</Button>
      </div>
    </main>
  )
}
