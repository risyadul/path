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

- `src/routes/` contains the file-based routes. The home URL redirects to Live. The user and replay detail routes are available at `/users/$userId` and `/replays/$sessionId`.
- `src/lib/insights-search.ts` defines the URL state pattern. For example, `/insights?from=2026-11-01&to=2026-11-28&granularity=week` carries an inclusive range. A complete, ordered pair of ISO dates is required to use a range. Granularity is `hour`, `day`, `week` or `month` and defaults to `day`.
- `src/router.ts` constructs the router with a TanStack Query client. The root route provides that client to React.
- `src/components/ui/` contains locally owned shadcn/ui primitives. See the [shadcn/ui license](./THIRD_PARTY_NOTICES.md).
- `src/styles/tokens.css` contains the placeholder palette. The document follows the system theme by default. Set `data-theme="light"` or `data-theme="dark"` on `<html>` to override it.
- `src/lib/api/` contains the JSON transport. Set `VITE_API_BASE_URL` in the build environment or a local `.env.local` to an absolute HTTP(S) URL or an origin-relative prefix such as `/api`. With the variable unset, requests use the dashboard origin. Pass a decoder to validate response data and an optional `AbortSignal` to cancel a request. Requests time out after 30 seconds by default. Override the deadline with `timeoutMs`. The OpenAPI-generated client will replace manually typed requests in M1.

Serve `dist/` with an HTML fallback to `index.html` for dashboard routes so direct navigation and refresh work. The size check follows static imports from the Vite entry through its manifest, then removes the manifest from `dist/`. Load future chart and replay modules with dynamic imports to keep them out of that graph.

The `generate:routes` script sets `NODE_OPTIONS=--no-warnings` for `tsr generate` to suppress an upstream TanStack CLI circular-dependency warning.

## Supported browsers

Chrome/Edge 116+, Firefox 124+, Safari 17.4+ (iOS 17.4+). The API client combines the caller's
abort signal with a timeout through `AbortSignal.any`, which these versions are the first to
support. `vite.config.ts` sets the same `build.target`.
