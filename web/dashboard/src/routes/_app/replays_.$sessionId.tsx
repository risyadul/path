import { PlayerScreen } from "@/features/replays/player-screen"
import { validatePlayerSearch } from "@/features/replays/replays-search"
import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/replays_/$sessionId")({
  validateSearch: validatePlayerSearch,
  staticData: { title: "Replay" },
  component: PlayerRoute,
})

function PlayerRoute() {
  const { project } = Route.useRouteContext()
  const { sessionId } = Route.useParams()
  const { at } = Route.useSearch()

  if (!project) return null

  return (
    <PlayerScreen
      key={`${project.id}:${sessionId}`}
      projectId={project.id}
      sessionId={sessionId}
      at={at}
    />
  )
}
