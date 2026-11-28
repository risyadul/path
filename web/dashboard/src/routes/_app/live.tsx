import { LiveScreen } from "@/features/live/live-screen"
import { validateLiveSearch } from "@/features/live/live-search"
import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/live")({
  validateSearch: validateLiveSearch,
  staticData: { title: "Live" },
  component: LiveRoute,
})

function LiveRoute() {
  const { project } = Route.useRouteContext()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()

  if (!project) return null

  return (
    <LiveScreen
      key={project.id}
      projectId={project.id}
      search={{ q: search.q, type: search.type }}
      onSearchChange={(next) => {
        void navigate({
          search: (previous) => ({ ...previous, q: next.q, type: next.type }),
          replace: true,
        })
      }}
    />
  )
}
