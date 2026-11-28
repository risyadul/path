import { PersonScreen } from "@/features/users/person-screen"
import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/users_/$userId")({
  staticData: { title: "User" },
  component: PersonRoute,
})

function PersonRoute() {
  const { project } = Route.useRouteContext()
  const { userId } = Route.useParams()

  if (!project) return null

  return (
    <PersonScreen
      key={`${project.id}:${userId}`}
      projectId={project.id}
      personId={userId}
    />
  )
}
