import { RetentionScreen } from "@/features/retention/retention-screen"
import { validateRetentionSearch } from "@/features/retention/retention-search"
import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/retention")({
  validateSearch: validateRetentionSearch,
  staticData: { title: "Retention" },
  component: RetentionRoute,
})

function RetentionRoute() {
  const { project } = Route.useRouteContext()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()

  if (!project) return null

  return (
    <RetentionScreen
      key={project.id}
      projectId={project.id}
      search={search}
      onSearchChange={(next) => {
        void navigate({ search: { ...next, project: project.id } })
      }}
    />
  )
}
