import { DataScreen } from "@/features/data/data-screen"
import { validateDataSearch } from "@/features/data/data-search"
import { createFileRoute } from "@tanstack/react-router"

const WRITE_ROLES = new Set(["owner", "admin", "editor"])

export const Route = createFileRoute("/_app/data")({
  validateSearch: validateDataSearch,
  staticData: { title: "Data" },
  component: DataRoute,
})

function DataRoute() {
  const { project } = Route.useRouteContext()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()

  if (!project) return null

  // Older servers send no role; the API still enforces it on save.
  const canWrite = project.role === undefined || WRITE_ROLES.has(project.role)

  return (
    <DataScreen
      key={project.id}
      projectId={project.id}
      search={search}
      canWrite={canWrite}
      onSearchChange={(next, options) => {
        void navigate({
          search: { ...next, project: project.id },
          replace: options?.replace,
        })
      }}
    />
  )
}
