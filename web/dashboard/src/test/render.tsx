import { createDashboardQueryClient } from "@/lib/query-client"
import { createDashboardRouter } from "@/router"
import { createMemoryHistory, RouterProvider } from "@tanstack/react-router"
import { render } from "@testing-library/react"

export function renderDashboard(path: string) {
  const history = createMemoryHistory({ initialEntries: [path] })
  const queryClient = createDashboardQueryClient()
  queryClient.setDefaultOptions({ queries: { retry: false } })
  const router = createDashboardRouter(queryClient, history)
  const view = render(<RouterProvider router={router} />)
  return { router, queryClient, unmount: view.unmount }
}

export const searchOf = (
  router: ReturnType<typeof renderDashboard>["router"],
) => Object.fromEntries(new URLSearchParams(router.history.location.search))
