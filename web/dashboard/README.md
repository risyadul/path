# Path dashboard

Run from `web/dashboard` with Node 24.15 or later on the Node 24 LTS line and pnpm 11.28.12.

| Command          | Purpose                                                                                         |
| ---------------- | ----------------------------------------------------------------------------------------------- |
| `pnpm install`   | Install the exact versions in the lockfile. Resolution requires a two-week minimum release age. |
| `pnpm dev`       | Start the Vite development server.                                                              |
| `pnpm lint`      | Run ESLint and check Prettier formatting.                                                       |
| `pnpm format`    | Apply Prettier formatting.                                                                      |
| `pnpm typecheck` | Generate the file-based route tree and check strict TypeScript.                                 |
| `pnpm test`      | Run Vitest with Testing Library.                                                                |
| `pnpm build`     | Build to `dist/` and enforce a 150,000-byte gzip budget for initial JavaScript.                 |
| `pnpm preview`   | Serve the production build locally.                                                             |

## Structure

- `src/routes/` contains the file-based routes. `/login` is public; every other screen sits under the pathless `_app` layout, which loads `GET /me`, sends signed-out visitors to `/login?redirect=…` and keeps the selected project in the `project` search param (the first project when it is missing or unknown). The home URL redirects to Live. The user and replay detail routes are available at `/users/$userId` and `/replays/$sessionId`.
- `src/features/live/` is the Live events screen: it polls `GET /projects/{id}/events/live` every 2 s while the tab is visible and not paused, merges pages by `event_id`, keeps the newest 1,000 events, and renders them with `@tanstack/react-virtual`. Filters live in the URL, for example `/live?project=p1&q=order&type=track,network_error`.
- `src/lib/insights-search.ts` defines the URL state pattern. For example, `/insights?from=2026-11-01&to=2026-11-28&granularity=week` carries an inclusive range. A complete, ordered pair of ISO dates is required to use a range. Granularity is `hour`, `day`, `week` or `month` and defaults to `day`.
- `src/router.ts` constructs the router with a TanStack Query client. The root route provides that client to React.
- `src/components/ui/` contains locally owned shadcn/ui primitives. See the [shadcn/ui license](./THIRD_PARTY_NOTICES.md).
- `src/styles/tokens.css` holds the Path design tokens ("Swiss data instrument": warm paper and ink, hairline rules, colour reserved for event types and status) in OKLCH for light and dark. IBM Plex Sans and IBM Plex Mono are bundled through Fontsource, so the dashboard makes no font requests to third parties. The document follows the system theme by default. Set `data-theme="light"` or `data-theme="dark"` on `<html>` to override it.
- `src/lib/api/` contains the JSON transport. Set `VITE_API_BASE_URL` in the build environment or a local `.env.local` to an absolute HTTP(S) URL or an origin-relative prefix. With the variable unset, requests go to `/api/v1` on the dashboard origin. Requests send cookies, add `X-Path-CSRF: 1` to every non-GET request, and report a 401 to the handler that returns the user to sign-in. Pass a decoder to validate response data and an optional `AbortSignal` to cancel a request. Requests time out after 30 seconds by default. Override the deadline with `timeoutMs`. `schemas.ts` validates responses with Zod; objects are loose so new API fields do not break the dashboard.

Serve `dist/` with an HTML fallback to `index.html` for dashboard routes so direct navigation and refresh work. The size check follows static imports from the Vite entry through its manifest, then removes the manifest from `dist/`. Load future chart and replay modules with dynamic imports to keep them out of that graph.

The `generate:routes` script sets `NODE_OPTIONS=--no-warnings` for `tsr generate` to suppress an upstream TanStack CLI circular-dependency warning.

## Supported browsers

Chrome/Edge 116+, Firefox 124+, Safari 17.4+ (iOS 17.4+). The API client combines the caller's
abort signal with a timeout through `AbortSignal.any`, which these versions are the first to
support. `vite.config.ts` sets the same `build.target`.
