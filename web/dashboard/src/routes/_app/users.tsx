import { UsersScreen } from "@/features/users/users-screen"
import { validateUsersSearch } from "@/features/users/users-search"
import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/users")({
  validateSearch: validateUsersSearch,
  staticData: { title: "Users" },
  component: UsersRoute,
})

function UsersRoute() {
  const { project } = Route.useRouteContext()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()

  if (!project) return null

  return (
    <UsersScreen
      key={project.id}
      projectId={project.id}
      search={search}
      onSearchChange={(next) => {
        void navigate({
          search: (previous) => ({ ...previous, q: next.q }),
          replace: true,
        })
      }}
    />
  )
}
