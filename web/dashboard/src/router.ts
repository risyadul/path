import type { QueryClient } from "@tanstack/react-query"
import { createRouter, type RouterHistory } from "@tanstack/react-router"
import { routeTree } from "./routeTree.gen"

export function createDashboardRouter(
  queryClient: QueryClient,
  history?: RouterHistory,
) {
  const router = createRouter({ routeTree, history, context: { queryClient } })

  router.subscribe("onResolved", ({ fromLocation, pathChanged }) => {
    const title = router.state.matches.at(-1)?.staticData.title ?? "Not Found"
    document.title = `${title} · Path`
    // Leave focus alone on the first load (so Tab reaches the skip link) and on
    // search-only changes (so filter controls keep focus); move it on page changes.
    if (!fromLocation || !pathChanged) return
    document.getElementById("main")?.focus({ preventScroll: true })
  })

  return router
}

declare module "@tanstack/react-router" {
  interface StaticDataRouteOption {
    title?: string
  }

  interface Register {
    router: ReturnType<typeof createDashboardRouter>
  }
}
