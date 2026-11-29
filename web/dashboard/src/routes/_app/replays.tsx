import { ReplaysScreen } from "@/features/replays/replays-screen"
import { validateReplaysSearch } from "@/features/replays/replays-search"
import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/replays")({
  validateSearch: validateReplaysSearch,
  staticData: { title: "Replays" },
  component: ReplaysRoute,
})

function ReplaysRoute() {
  const { project } = Route.useRouteContext()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()

  if (!project) return null

  return (
    <ReplaysScreen
      key={project.id}
      projectId={project.id}
      search={search}
      onSearchChange={(next) => {
        void navigate({
          search: (previous) => ({ ...previous, ...next }),
          replace: true,
        })
      }}
    />
  )
}
