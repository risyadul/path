import { InsightsScreen } from "@/features/insights/insights-screen"
import { validateInsightsSearch } from "@/features/insights/insights-search"
import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/insights")({
  validateSearch: validateInsightsSearch,
  staticData: { title: "Insights" },
  component: InsightsRoute,
})

function InsightsRoute() {
  const { project } = Route.useRouteContext()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()

  if (!project) return null

  return (
    <InsightsScreen
      key={project.id}
      projectId={project.id}
      search={search}
      onSearchChange={(next) => {
        void navigate({ search: { ...next, project: project.id } })
      }}
    />
  )
}
