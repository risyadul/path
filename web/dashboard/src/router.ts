import type { QueryClient } from "@tanstack/react-query"
import { createRouter, type RouterHistory } from "@tanstack/react-router"
import { setUnauthorizedHandler } from "./lib/api"
import { meQueryKey } from "./lib/api/auth"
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

  // A 401 from any request means the session ended: forget the user and go to
  // sign-in, coming back to the same page afterwards.
  setUnauthorizedHandler(() => {
    queryClient.removeQueries({ queryKey: meQueryKey })
    const { pathname, href } = router.state.location
    if (pathname === "/login") return
    void router.navigate({
      to: "/login",
      search: { redirect: href },
      replace: true,
    })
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
