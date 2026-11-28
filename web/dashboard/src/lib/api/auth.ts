import { queryOptions } from "@tanstack/react-query"
import { apiRequest } from "./index"
import { emptyBody, meSchema, type Me } from "./schemas"

export const meQueryKey = ["me"] as const

const ignoreBody = (body: unknown) => {
  emptyBody.parse(body)
}

export function login(credentials: { email: string; password: string }) {
  return apiRequest("/auth/login", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(credentials),
    decode: ignoreBody,
    onUnauthorized: "throw",
  })
}

export function logout() {
  return apiRequest("/auth/logout", {
    method: "POST",
    decode: ignoreBody,
    onUnauthorized: "throw",
  })
}

export function fetchMe(
  options: { signal?: AbortSignal; onUnauthorized?: "notify" | "throw" } = {},
): Promise<Me> {
  return apiRequest("/me", {
    ...options,
    decode: (body) => meSchema.parse(body),
  })
}

export const meQueryOptions = queryOptions({
  queryKey: meQueryKey,
  queryFn: ({ signal }) => fetchMe({ signal }),
  staleTime: 5 * 60_000,
})
