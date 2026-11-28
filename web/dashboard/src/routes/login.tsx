import { LoginPage } from "@/features/auth/login-page"
import { safeRedirect } from "@/features/auth/redirect"
import { fetchMe, meQueryKey } from "@/lib/api/auth"
import { createFileRoute, redirect } from "@tanstack/react-router"

type LoginSearch = { redirect?: string }

export const Route = createFileRoute("/login")({
  validateSearch: (search: Record<string, unknown>): LoginSearch => ({
    redirect: safeRedirect(search.redirect),
  }),
  staticData: { title: "Sign in" },
  beforeLoad: async ({ context: { queryClient }, search }) => {
    // Already signed in (for example a bookmarked sign-in page): go straight in.
    const me = await queryClient
      .query({
        queryKey: meQueryKey,
        queryFn: ({ signal }) => fetchMe({ signal, onUnauthorized: "throw" }),
        retry: false,
      })
      .catch(() => undefined)
    if (me) {
      // eslint-disable-next-line @typescript-eslint/only-throw-error -- TanStack Router redirects are Response objects.
      throw redirect({ href: search.redirect ?? "/live", replace: true })
    }
  },
  component: LoginRoute,
})

function LoginRoute() {
  const { redirect: destination } = Route.useSearch()
  return <LoginPage destination={destination ?? "/live"} />
}
