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
| `pnpm build`     | Build to `dist/`; enforce 150,000 bytes gzip of initial JavaScript and 300,000 per route chunk. |
| `pnpm preview`   | Serve the production build locally.                                                             |

## Structure

- `src/routes/` contains the file-based routes. `/login` is public; every other screen sits under the pathless `_app` layout, which loads `GET /me`, sends signed-out visitors to `/login?redirect=…` and keeps the selected project in the `project` search param (the first project when it is missing or unknown). The home URL redirects to Live. The user and replay detail routes are available at `/users/$userId` and `/replays/$sessionId`.
- `src/features/live/` is the Live events screen: it polls `GET /projects/{id}/events/live` every 2 s while the tab is visible and not paused, merges pages by `event_id`, keeps the newest 1,000 events, and renders them with `@tanstack/react-virtual`. Filters live in the URL, for example `/live?project=p1&q=order&type=track,network_error`.
- `src/features/query/` is the query bar shared by Insights, Funnels and Retention: date presets (Today … 12M) or a custom inclusive range, granularity, compare to the previous period and global filters. The whole query lives in the URL and is validated with Zod (`query-search.ts` plus one `*-search.ts` per screen), so a link reproduces the view; defaults are left out of the URL and invalid values fall back to them. Dates are UTC calendar days. Example: `/insights?range=7d&series=[{"event":"Order Created","measure":"uniques"}]&breakdown={"kind":"context","key":"os_name"}`.
- `src/features/pickers/` holds the event and property pickers: an ARIA combobox (search box + listbox, ↑/↓, Enter, Escape) backed by `GET …/event-names` and `GET …/property-keys`.
- `src/features/insights/`, `funnels/`, `retention/` and `users/` are the analysis screens. Request bodies are built by pure functions (`request.ts`) from the URL state. Insights draws with ECharts through `src/features/charts/`: `runtime.ts` registers only the line and bar charts, grid, tooltip and the SVG renderer, and is loaded with a dynamic import on first use; option builders are pure functions themed from the design tokens (`--chart-1…8`) and redraw when the theme changes. Every chart has a text summary and a table with the same numbers. Retention shading uses the `--heat-1…6` tokens, each paired with a text colour that meets AA in both themes.
- `src/features/data/` is the Data screen: defined events (saved rules over captured taps and screens, resolved by the API at query time) and the project's event names with type, 30-day volume and last seen. The drawer builds a rule from conditions (`rule.ts`), previews it live (`POST …/defined-events/preview`: 30 daily counts drawn as an SVG bar chart, plus the newest matches) and saves it; viewers can preview but not save. `/data?edit=<id>` opens a definition and `/data?draft={"rule":…}` a pre-filled new one, which is what "Define from this tap" in the Live and user event details links to. Analysis screens refer to defined events as `{"defined":"<uuid>"}` in the URL (`src/features/pickers/event-ref.ts`) and the event picker lists them first.
- `src/features/replays/` is the Replays list (date range, person and screen filters in the URL) and the player at `/replays/$sessionId?at=<epoch ms>`. The player downloads every chunk of the manifest four at a time; the API sends them with `Content-Encoding: gzip`, so the browser hands `src/lib/replay/decode.ts` plain protobuf (spec/replay/v1/replay.proto, no generated code). `timeline.ts` merges the records and finds idle stretches; the stage draws the masked frame, the touch trail and a hatched placeholder for secure windows on a canvas. Frames become `ImageBitmap`s through `createImageBitmap`, so no image URL is needed. Space plays or pauses, ←/→ move ten seconds and `<`/`>` change the speed. Users and Live link into it.
- `src/features/heatmaps/` ranks a screen's tapped elements and draws 4 dp tap bins as a density layer (colours from `--chart-1`, `--chart-2` and `--danger`) over the newest replay frame of the screen; without one, element outlines stand in for the screen.
- `src/features/settings/` edits the project's replay, masking and remote-switch settings (`GET`/`PUT …/settings`). Owners and admins can save; other roles see the settings read-only.
- `src/features/reports/` is Open / Save / Save as for saved reports. A saved report stores the URL query without the project; `report=<id>` in the URL marks the open report so changes show as unsaved.
- Live (`src/features/live/`) asks for events `after` the cursor; the API returns the oldest events after `cursor − 5 s`, oldest first, so pages overlap and are deduplicated by `event_id` while the list stays newest first. A full page of repeats keeps the current cursor instead of following one back into the overlap window.
- `src/router.ts` constructs the router with a TanStack Query client. The root route provides that client to React.
- `src/components/ui/` contains locally owned shadcn/ui primitives. See the [shadcn/ui license](./THIRD_PARTY_NOTICES.md).
- `src/styles/tokens.css` holds the Path design tokens ("Swiss data instrument": warm paper and ink, hairline rules, colour reserved for event types and status) in OKLCH for light and dark. IBM Plex Sans and IBM Plex Mono are bundled through Fontsource, so the dashboard makes no font requests to third parties. The document follows the system theme by default. Set `data-theme="light"` or `data-theme="dark"` on `<html>` to override it.
- `src/lib/api/` contains the JSON transport. Set `VITE_API_BASE_URL` in the build environment or a local `.env.local` to an absolute HTTP(S) URL or an origin-relative prefix. With the variable unset, requests go to `/api/v1` on the dashboard origin. Requests send cookies, add `X-Path-CSRF: 1` to every non-GET request, and report a 401 to the handler that returns the user to sign-in. Pass a decoder to validate response data and an optional `AbortSignal` to cancel a request. Requests time out after 30 seconds by default. Override the deadline with `timeoutMs`. `schemas.ts` validates responses with Zod; objects are loose so new API fields do not break the dashboard.

Serve `dist/` with an HTML fallback to `index.html` for dashboard routes so direct navigation and refresh work. The size check follows static imports from the Vite entry through its manifest for the initial budget, then, for each lazily loaded route, adds up everything the route loads beyond that (static and dynamic imports, including ECharts for Insights) against the route budget. It removes the manifest from `dist/` afterwards. Load chart and replay modules with dynamic imports to keep them out of the initial graph.

The `generate:routes` script sets `NODE_OPTIONS=--no-warnings` for `tsr generate` to suppress an upstream TanStack CLI circular-dependency warning.

## Supported browsers

Chrome/Edge 116+, Firefox 124+, Safari 17.4+ (iOS 17.4+). The API client combines the caller's
abort signal with a timeout through `AbortSignal.any`, which these versions are the first to
support. `vite.config.ts` sets the same `build.target`.
