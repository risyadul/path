import { ParityScreen } from "@/features/parity/parity-screen"
import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/settings_/migration")({
  staticData: { title: "Migration" },
  component: MigrationRoute,
})

function MigrationRoute() {
  const { project } = Route.useRouteContext()
  if (!project) return null
  return <ParityScreen key={project.id} projectId={project.id} />
}
