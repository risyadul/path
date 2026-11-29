import { HeatmapsScreen } from "@/features/heatmaps/heatmaps-screen"
import { validateHeatmapsSearch } from "@/features/heatmaps/heatmaps-search"
import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/heatmaps")({
  validateSearch: validateHeatmapsSearch,
  staticData: { title: "Heatmaps" },
  component: HeatmapsRoute,
})

function HeatmapsRoute() {
  const { project } = Route.useRouteContext()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()

  if (!project) return null

  return (
    <HeatmapsScreen
      key={project.id}
      projectId={project.id}
      search={search}
      onSearchChange={(next, options) => {
        void navigate({
          search: (previous) => ({ ...previous, ...next }),
          replace: options?.replace,
        })
      }}
    />
  )
}
