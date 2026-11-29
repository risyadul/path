# Run Path locally

Use Docker Engine with the Compose plugin. On macOS, an existing Colima VM can run the stack. The smoke test needs `curl`, `gzip`, and `jq`. Host tests use Go 1.26.

From the repository root:

```sh
colima start --cpu 4 --memory 6
cp deploy/.env.example deploy/.env
make -C deploy up
make -C deploy smoke
```

Replay chunks go to an S3-compatible object store. By default `deploy/.env.example` enables the `bundled-s3` Compose profile, which runs SeaweedFS (`chrislusf/seaweedfs`, pinned by tag and digest) as a single `weed server -s3` process. It reads `PATH_S3_ACCESS_KEY` and `PATH_S3_SECRET_KEY` from `deploy/.env`, creates the private `PATH_S3_BUCKET` (default `path-replay`), and keeps data in the `seaweedfs-data` volume. Its healthcheck writes and deletes a probe object (`healthcheck/probe`) with those credentials, so the collector and API start only once signed writes work. Anonymous requests are refused. SeaweedFS's master, volume and filer servers have no authentication, so they listen on the container's loopback interface only; only the SigV4-signed S3 gateway (8333) listens on the container's network address, together with its gRPC port (18333), which SeaweedFS cannot bind separately. The container joins only the internal `storage` network, which the collector and API share with it, so Caddy, HAProxy, ClickHouse, Postgres and the parity job cannot reach it at all.

## Network and credentials

HAProxy publishes `http://127.0.0.1:18080` and forwards TCP to Caddy. Set `PATH_HTTP_PORT` to change the host port. `/healthz` and `/v1/*` route to the collector, and `/api/*` routes to the API. Every other path serves the dashboard. Each service's `/readyz` endpoint is reachable from inside Compose on port 8080; the edge returns 404 for `/readyz`.

ClickHouse HTTP (8123) and Postgres (5432) are reachable on the default Compose network; SeaweedFS S3 (8333) only on the `storage` network (default subnet `172.31.243.0/24`, set `PATH_STORAGE_SUBNET` if it conflicts; it has no fixed service addresses). If the default `172.31.242.0/24` network conflicts with another network, set `PATH_NETWORK_SUBNET`, `PATH_NETWORK_IP_RANGE`, `PATH_COLLECTOR_IP`, `PATH_API_IP`, `PATH_MIGRATE_IP`, `PATH_CADDY_IP`, and `PATH_EDGE_IP` together. Pick five distinct IPv4 service addresses (six with the parity job's `PATH_PARITY_IP`) outside the dynamic range and leave the gateway available. The default dynamic range is `172.31.242.128/25`. Recreate the Compose network after changing these settings.

The ClickHouse migration user uses SHA-256 authentication and accepts connections from the migrator's fixed IP or IPv4 loopback. The migrator provisions `path_ingest` for inserts and `path_query` for read-only queries. Each account accepts connections only from its service's fixed IPv4 address. The query profile caps each query at 15 seconds and 512 MiB.

The migrator uses the Postgres admin credentials to create the API's `path_api` login. Set a separate `POSTGRES_API_PASSWORD` in `deploy/.env`. The login can read `users`, `projects` and `members`, read and write `sessions` and `saved_reports`, read, insert and update `project_settings`, and read, insert and delete `replay_orphan_projects`. It has no access to `write_keys` and cannot create schema objects. Postgres and SeaweedFS each have a 512 MiB container memory limit. The migrator and HAProxy each have a 128 MiB limit.

## Dashboard and API

The `caddy` image is built from `deploy/caddy/Dockerfile`. It builds `web/dashboard` with pnpm and copies `dist/` into the image, so the first build downloads Node packages. Caddy serves `index.html` for dashboard routes with `Cache-Control: no-cache`, and hashed files under `/assets/` with a one-year immutable cache. A missing asset returns 404. Dashboard and API responses carry a strict Content Security Policy (`default-src 'self'; frame-ancestors 'none'`) and related security headers. Serve the public site over HTTPS and add HSTS at the TLS terminator.

Set `PATH_BOOTSTRAP_ADMIN_EMAIL` and `PATH_BOOTSTRAP_ADMIN_PASSWORD` (at least 12 characters) to create the first dashboard account. The migrator creates the account once, stores an argon2id hash, and makes it an owner of every project that exists when it runs. Later runs leave the password unchanged. Remove the password from `deploy/.env` after the first start if you do not need it for reruns.

Signing in sets an HttpOnly, SameSite=Strict session cookie named `__Host-path_session` with a 14-day sliding expiry. Browsers accept it only over HTTPS. For plain-HTTP localhost, `deploy/.env.example` sets `PATH_INSECURE_COOKIES=1`, which names the cookie `path_session` and drops `Secure`. Never set it on a public deployment. The API rate-limits sign-in attempts per client address and failed attempts per email, in memory per API process. State-changing API requests must send `X-Path-CSRF: 1`. The endpoints are described in [`spec/openapi/api.v1.yaml`](../spec/openapi/api.v1.yaml).

API reads from ClickHouse use bound query parameters, `readonly=2`, result row and byte caps, and a 10-second `max_execution_time` plus a matching request deadline. ClickHouse cancels a read when the API drops the request. The `path_query_limits` profile lets a query lower `max_execution_time` but caps it at 15 seconds, and pins `readonly` and the 512 MiB memory limit. Analytics queries (insights, funnels, retention, persons) read `path.events` with `FINAL` so retried copies of an event count once, and resolve identity merges through the latest `person_overrides` row. A query that hits a time, memory or result limit returns HTTP 422 `query_too_expensive`.

The migrator also creates the collector's `path_collector` login with `POSTGRES_COLLECTOR_PASSWORD`. That role can only read `write_keys` and `project_settings` and holds at most four connections. Server images build from the repository root because `server/go.mod` uses the local `spec` module; the root `.dockerignore` sends only `server/` and `spec/`.

## Object storage

The collector writes replay chunks and the API reads and expires them through the S3 API with AWS Signature Version 4, so any S3-compatible store works:

| Setting | Default | Notes |
|---|---|---|
| `PATH_S3_ENDPOINT` | `http://seaweedfs:8333` | Origin only, for example `https://s3.eu-central-1.amazonaws.com`, `https://<account>.r2.cloudflarestorage.com` or `https://s3.eu-central-003.backblazeb2.com`. |
| `PATH_S3_REGION` | `us-east-1` | R2 uses `auto`. |
| `PATH_S3_BUCKET` | `path-replay` | Create it yourself on an external store. Keep it private. |
| `PATH_S3_ACCESS_KEY`, `PATH_S3_SECRET_KEY` | required | Grant get, put, delete and list on the bucket only. |
| `PATH_S3_FORCE_PATH_STYLE` | `1` | `0` uses virtual-hosted addressing (`<bucket>.<endpoint host>`). |

To use an external store, remove `bundled-s3` from `COMPOSE_PROFILES` in `deploy/.env` and set the variables above; the collector and API start without the SeaweedFS container. Objects are named `replay/{project_id}/{yyyy}/{mm}/{dd}/{session_id}/{chunk_index:08}.pb.gz`, where the date is the session start encoded in the UUIDv7 `session_id`, and stored with `Content-Encoding: gzip` and an `x-amz-meta-sha256` hash of the decoded chunk. The collector writes with `If-None-Match: *` so the first copy of a chunk wins; on a store that ignores conditional writes, a resend that races an earlier, unindexed write of the same chunk can still replace it. Path enforces replay retention itself, so do not add bucket lifecycle rules shorter than the longest project retention.

## Shadow-mode parity job (optional)

The `parity` service compares daily event counts from Mixpanel with Path's own counts and writes them to `path.parity_daily`, which the dashboard's Migration page reads. It is off by default and runs under the `parity` Compose profile: `docker compose --profile parity up -d parity`. The procedure, the gate and every setting are in [`docs/cutover.md`](../docs/cutover.md).

Set `CLICKHOUSE_PARITY_PASSWORD` (distinct from the other ClickHouse passwords) and the migrator provisions a `path_parity` account that can only `SELECT` from `path.events` and `INSERT` into `path.parity_daily`, from `PATH_PARITY_IP` (default `172.31.242.15`; set it with the other service IPs). Without the password the migrator drops the account. The Mixpanel service account (`PATH_MIXPANEL_SERVICE_ACCOUNT_USER`, `PATH_MIXPANEL_SERVICE_ACCOUNT_SECRET`) belongs in `deploy/.env` only; the job never logs it and sends it only over HTTPS to the configured Mixpanel region.

## Edge and VPS firewall

HAProxy tracks active TCP connections, with a ceiling of 256 per IPv4 source or IPv6 /64 and 2,048 total. Overflow connections close before reaching Caddy. HAProxy passes the socket source in PROXY v2. Caddy accepts PROXY metadata only from `PATH_EDGE_IP` and replaces the collector's `X-Forwarded-For` with the resolved client address. Only HAProxy publishes a host port. Stock Caddy has a five-second header timeout, a 30-second keep-alive idle timeout, a 512 MiB container limit, and a 410 MiB Go memory target. The collector controls upload progress. Caddy adds `Connection: close` to every collector error response to an HTTP/1.x POST, because the collector can reject an upload before reading its body and Caddy then closes the connection.

For a public Linux VPS, keep a connection limit at the host firewall as well. Put it on the public TCP listener before userspace and keep Caddy's container port private. For a Docker-published TLS port with Docker's iptables backend, the following example caps the public destination at 256 connections per IPv4 source. Substitute your interface, public destination as seen by the host, and published port. Persist the rule using the VPS firewall configuration. [Docker firewall chains](https://docs.docker.com/engine/network/firewall-iptables/)

```sh
sudo iptables -I DOCKER-USER -i eth0 -p tcp --syn \
  -m conntrack --ctstate NEW --ctdir ORIGINAL --ctorigdst 203.0.113.10 --ctorigdstport 443 \
  -m connlimit --connlimit-above 256 --connlimit-mask 32 --connlimit-saddr \
  -j REJECT --reject-with tcp-reset
```

For native IPv6 publishing, use the equivalent IPv6 rule with a /64 mask and preserve source addresses through the Docker network. For a host-process TLS listener, apply the equivalent rule in `INPUT` on its public port. For Docker's nftables backend, use a separate forward-hook chain, matching the original destination and tracking concurrent connections per source or IPv6 prefix. Use TCP-only ingress with this configuration so all connections pass through the same limit.

For a CDN deployment, restrict the public origin at the firewall to the CDN's documented egress ranges. Configure Caddy's `trusted_proxies static` with those exact ranges and use a client-IP header that the CDN overwrites. For an appended `X-Forwarded-For` chain, use `trusted_proxies_strict` so Caddy resolves the first untrusted hop from the right. Caddy forwards just that resolved address to the collector. A CDN or host proxy that terminates TCP changes the peer that HAProxy and the host firewall see. Set their connection limits for the shared upstream peers and enforce per-viewer protection at the CDN. [Caddy proxy trust settings](https://caddyserver.com/docs/caddyfile/options#trusted-proxies)

## Collector

Write keys live in Postgres `write_keys` as SHA-256 hashes. The collector loads active keys at startup and refreshes them every 30 seconds, so a revoked key stops working within one refresh. If a refresh fails, the collector keeps the last loaded keys for up to ten minutes, so a key revoked during a long Postgres outage does not stay valid. Until the first load succeeds, and while the loaded keys are more than ten minutes old, `/readyz` fails and batch and config requests get HTTP 503 with `Retry-After`. For local development or a first install, set `PATH_BOOTSTRAP_PROJECT_ID`, `PATH_BOOTSTRAP_WRITE_KEY` and optionally `PATH_BOOTSTRAP_PROJECT_NAME`; the migrator upserts that project and key on every run and leaves a revoked bootstrap key revoked. Treat write keys as public because they ship in mobile apps.

A batch accepts 1–2,000 events and at most 2,500,000 uncompressed bytes. Gzip requests may send up to 2,750,000 compressed bytes and expand to at most the greater of 64 KiB or 50 times the declared wire size, subject to the same uncompressed limit. Over-limit batches always get HTTP 413 with a JSON body whose `code` is `batch_too_large`, `too_many_events` or `compression_ratio_exceeded`. A missing `Content-Length` returns HTTP 411. Malformed JSON or an invalid envelope returns HTTP 400. Every error body follows `spec/schema/v1/error-response.json`.

The response contains one result for each input index in order. The collector validates each event against the live v1 schema after truncating free-form strings and stripping unknown structured fields, and logs only the count of stripped fields. Invalid events get `drop` with a reason. It corrects device clock skew of more than two minutes by comparing `sent_at` with the time the request arrived, drops events more than an hour in the future or older than seven days, and stores both the corrected and the client timestamp. Person IDs are UUIDv5 values derived from the project and the user or anonymous ID; `identify` and `alias` events also write `person_distinct_ids` and `person_overrides` rows.

Valid events are inserted into ClickHouse with async inserts that wait for the acknowledgement. A result is `accepted` only after ClickHouse acknowledges the insert, which it does once the flush holding the rows has written its part. If an insert fails, every valid event gets `retry`. Storage is at-least-once: collector inserts turn deduplication off (`insert_deduplicate=0`, `async_insert_deduplicate=0`, no `insert_deduplication_token`), so a resent batch is stored again. Deduplication cannot stay on safely. ClickHouse 25.8 combines concurrent async inserts into one flush and deduplicates the whole flush into a non-replicated table with a deduplication window (`path.events` keeps its unused window of 1024) by the token of its first insert, so a resent batch that led a flush got every other batch in that flush dropped after ClickHouse had acknowledged them. `path.events` sorts by `(project_id, event, toDate(timestamp), person_id, event_id)`, so `FINAL` and background merges collapse copies of an event on the same UTC day even when skew correction gave them different timestamps. Queries that do not use `FINAL` deduplicate by `(project_id, event_id)`; `FINAL` queries still count twice the rare copies whose corrected timestamps fall on different UTC days. The collector never logs event payloads or write keys.

At most `PATH_CLICKHOUSE_MAX_INSERTS` batches (default 32, at most 256) insert at once across all requests, and the ClickHouse client opens at most four connections more than that. A batch waits up to two seconds for an insert slot; after that its valid events get `retry`. ClickHouse `max_concurrent_insert_queries` is 40 in `clickhouse/server.xml`; raise it with the collector setting. After five consecutive failed or timed-out inserts (each insert has a ten-second deadline), the collector stops sending inserts for five seconds and answers batches with HTTP 503 and `Retry-After`. Then one probe batch is inserted: success resumes normal ingestion and failure starts another cool-down.

`PATH_BATCH_DECODE_BUDGET_BYTES` bounds the live heap of batches in flight. Each decoded byte is charged four times, because a batch's body, decoded JSON values and rows measured 3.9 bytes of live heap per decoded byte. The budget defaults to 160,000,000 bytes, which is also the minimum: each client share must hold the 10,000,000-byte charge of one maximum batch, so a valid batch never gets a 429 loop. Headers do not reserve body capacity. The collector charges plain bodies as it reads them. It decompresses gzip while the body streams in and charges only decoded bytes, since the compressed bytes are never buffered. It drops each raw event once validated and streams rows to ClickHouse instead of buffering them again. It releases the charge when the request finishes. Requests with a declared wire size or decoded size above 256 KiB share at most 80% of the budget.

A single IPv4 address or IPv6 /64 can hold at most 1/16 of the total budget at a time, or 10,000,000 charged bytes by default, which is exactly one maximum batch. Each client can start 20 batches per second with a burst of 40. `PATH_BATCH_MAX_IN_FLIGHT_PER_IP` defaults to 64 as a backstop. Devices sharing a public IP also share these allowances. Reaching any admission limit returns HTTP 429 with `Retry-After: 1`; 429 means transient contention only.

Uploads start with ten seconds of time credit. Each KiB received adds a second of credit, capped at ten seconds, so a rate below 1 KiB/s spends credit. When the credit runs out, the collector returns HTTP 408. The overall upload deadline is still the declared wire size divided by 2 KiB/s, with a 30-second minimum and a 120-second maximum. After HTTP 408 or 429, SDKs should shrink the next batch and retry with backoff and jitter. Honor `Retry-After` as the minimum delay when present.

The collector requires a finite `GOMEMLIMIT` and caps the budget at half of that limit, leaving the other half for everything else. At the default budget, batches in flight hold about 160 MB of the 384 MiB Go limit that Compose sets, under a 512 MiB container memory limit and a two-CPU cap. Invalid property values are rejected before schema validation, stopping at the first non-string value of an event.

`POST /v1/replay` takes one gzip-compressed protobuf `ReplayChunk` (spec/replay/v1/replay.proto, at most 1 MiB decoded) and shares the batch byte budget and per-client admission. It stores a chunk only while the project's settings enable replay and the session is sampled, writes the object first and then its `path.replay_index` row, and answers `{"status":"accepted"}`. Chunks are first-write-wins: the collector reads the session's index rows first (the `path_ingest` account may `SELECT` `path.replay_index` for this), accepts a resend of the same decoded chunk without writing, answers 409 for other content under a stored chunk index or another `anonymous_id` than the session's lowest stored chunk, and 413 `session_too_large` once a session stores 200 MiB. Object writes have 16 slots and a circuit breaker; an upload waits at most 500 ms for a slot before its body is read (503 otherwise), so uploads never hold memory while object storage is slow. While decoding, a chunk is charged four times its wire plus decoded size, then only its wire size until the write ends; replay uploads together hold at most a quarter of the large-upload share of the budget. Index reads and inserts share the event insert gate. `GET /v1/config` requires a Bearer token and exactly one each of `app_version`, `sdk_name` and `sdk_version`, each at most 255 characters. It serves the project's settings from Postgres `project_settings` (refreshed every 30 seconds; replay stays off until they load or for a project without a row) with an ETag scoped to the project.

Owners and admins edit those settings in the dashboard (`PUT /api/v1/projects/{id}/settings` with `If-Match`; a concurrent save gets 409 `settings_conflict`). A settings row that fails validation is served with safe defaults for its invalid parts (replay off, then no masking rules, then no blocked versions) and keeps its kill switch. The API hides replay chunks older than the project's current retention and runs an hourly job that deletes object days past it; index rows expire by TTL. The same job deletes the `replay/{project_id}/` objects of a project that has been missing from Postgres for seven days in a row (tracked in `replay_orphan_projects`). Their index rows stay until TTL, because the API's ClickHouse account is read-only; without the project nobody can reach them. The job never lists or deletes anything outside `replay/`. The dashboard decodes replay frames in the browser with `createImageBitmap` and draws them on canvases, so the CSP's `img-src` stays `'self'`.

## Migrations

Compose waits for the databases to be reachable, runs `migrate`, then starts the collector and API after it exits successfully. The runner records the version and SHA-256 of each file in ClickHouse `path_migrations.versions` and PostgreSQL `public.path_schema_migrations`. A changed file, a legacy ledger row without a checksum, or an applied version newer than the last bundled migration stops the runner.

Append a consecutively numbered SQL file for schema changes. Git normalizes migration files to LF so their checksums survive cross-platform checkouts. PostgreSQL applies SQL and records versions in a transaction. ClickHouse executes statements separated by a line containing `-- path:statement`. Keep each ClickHouse statement safe to replay after partial application.

ClickHouse `0003_event_columns.sql` replaces the M0 element columns with columns that follow the v1 element schema and adds `client_timestamp` and `previous_id`. `0005_events_order_by_event_id.sql` rebuilds `path.events` with `event_id` in place of `timestamp` at the end of the sorting key; `CREATE OR REPLACE` copies the existing rows and swaps the table in atomically, so replaying it is safe. Rows inserted during the copy are not carried over, and `make -C deploy up` starts the new migrator while the old collector is still running. On an existing stack, stop the collector first (`docker compose -f deploy/docker-compose.yml stop collector`, then `make -C deploy up`). A new stack has no rows to lose. The comments in `0001_init.sql` predate at-least-once storage, and the comment in 0005 predates turning insert deduplication off: a resent batch is now always stored again, not only when it shares an async flush. This README describes the current behavior. The pre-release ClickHouse `0001_init.sql` was edited in place to add a primary key prefix for `events`. Reset disposable volumes created from the earlier scaffold before trying this schema. Ordinary ClickHouse queries can count an event twice until merge. `FINAL` collapses copies of an event on the same UTC day and cannot use the `by_person` projection.

ClickHouse `0008_replay_first_write_wins.sql` rebuilds `path.replay_index` the same way, adding `content_sha256` and partitioning by the session start in `session_id` (`UUIDv7ToDateTime`) instead of each chunk's `started_at`. On an existing stack, stop the collector before `make -C deploy up` so no chunk is indexed during the copy. Rows indexed before it have an empty `content_sha256`, so a resend of one of those chunks gets 409 `chunk_conflict`.

## Tests and logs

With the stack running, execute from the repository root:

```sh
(cd server && go vet ./... && go vet -tags=integration ./... && go test -race -count=1 ./...)
(cd server && go test -race -count=1 -tags=integration ./...)
(cd server && go test -count=1 -run '^TestBatchAdmissionUnderSimulatedPressure$' -v ./collector)
make -C deploy logs
```

Integration tests discover the published HAProxy address from Compose. `PATH_BASE_URL` overrides the address for functional tests. The connection-limit and CGNAT tests always use the Compose listener.

## Stop or reset

`make -C deploy down` stops the stack and keeps its data volumes. To reset disposable local data, including volumes from the earlier pre-migration scaffold:

```sh
docker compose -f deploy/docker-compose.yml down -v
make -C deploy up
```

## Deferred

- Per-project TTL.
- Choosing JSON or String for ClickHouse event properties.
- Per-key rate limiting.
- Image digest pinning through Renovate.
