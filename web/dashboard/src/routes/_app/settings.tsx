import { SettingsScreen } from "@/features/settings/settings-screen"
import { createFileRoute } from "@tanstack/react-router"

const ADMIN_ROLES = new Set(["owner", "admin"])

export const Route = createFileRoute("/_app/settings")({
  staticData: { title: "Settings" },
  component: SettingsRoute,
})

function SettingsRoute() {
  const { project } = Route.useRouteContext()

  if (!project) return null

  return (
    <SettingsScreen
      key={project.id}
      projectId={project.id}
      projectName={project.name}
      // Older servers send no role; the API still enforces it on save.
      canEdit={project.role === undefined || ADMIN_ROLES.has(project.role)}
    />
  )
}
