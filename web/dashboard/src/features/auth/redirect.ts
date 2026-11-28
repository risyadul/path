/** Only same-app paths are accepted as a post-sign-in destination. */
export function safeRedirect(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined
  if (!value.startsWith("/") || value.startsWith("//")) return undefined
  if (value.startsWith("/\\") || value === "/login") return undefined
  if (value.startsWith("/login?") || value.length > 2048) return undefined
  return value
}
