import { FunnelsScreen } from "@/features/funnels/funnels-screen"
import { validateFunnelsSearch } from "@/features/funnels/funnels-search"
import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/funnels")({
  validateSearch: validateFunnelsSearch,
  staticData: { title: "Funnels" },
  component: FunnelsRoute,
})

function FunnelsRoute() {
  const { project } = Route.useRouteContext()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()

  if (!project) return null

  return (
    <FunnelsScreen
      key={project.id}
      projectId={project.id}
      search={search}
      onSearchChange={(next) => {
        void navigate({ search: { ...next, project: project.id } })
      }}
    />
  )
}
