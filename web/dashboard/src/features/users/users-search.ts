export type UsersSearch = { q?: string }

export const MAX_USERS_QUERY_LENGTH = 200

/** `/users?q=u_402` keeps the person search in the URL. */
export function validateUsersSearch(
  search: Record<string, unknown>,
): UsersSearch {
  const q =
    typeof search.q === "string" && search.q.trim() !== ""
      ? search.q.trim().slice(0, MAX_USERS_QUERY_LENGTH)
      : undefined
  return { q }
}
