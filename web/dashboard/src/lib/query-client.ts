import { QueryClient } from "@tanstack/react-query"
import { ApiError } from "./api"

export function createDashboardQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        retry: (failureCount, error) => {
          if (failureCount >= 2 || !(error instanceof ApiError)) return false

          const { details } = error
          return (
            details.kind === "network" ||
            (details.kind === "http" &&
              details.status >= 500 &&
              details.status < 600)
          )
        },
      },
    },
  })
}
