# Run Path locally

Use Docker Engine with the Compose plugin. On macOS, an existing Colima VM can run the stack. The smoke test needs `curl`, `gzip`, and `jq`. Host tests use Go 1.26.

From the repository root:

```sh
colima start --cpu 4 --memory 6
cp deploy/.env.example deploy/.env
make -C deploy up
make -C deploy smoke
```

The first build compiles the pinned MinIO server and client from source. CI builds the same image and caches its build layers. MinIO creates the private `path-replay` bucket before its healthcheck passes.

## Network and credentials

HAProxy publishes `http://127.0.0.1:18080` and forwards TCP to Caddy. Set `PATH_HTTP_PORT` to change the host port. `/healthz` and `/v1/*` route to the collector, and `/api/healthz` routes to the API. Each service's `/readyz` endpoint is reachable from inside Compose on port 8080.

ClickHouse HTTP (8123), Postgres (5432), and MinIO S3 (9000) are reachable on the Compose network. If the default `172.31.242.0/24` network conflicts with another network, set `PATH_NETWORK_SUBNET`, `PATH_NETWORK_IP_RANGE`, `PATH_COLLECTOR_IP`, `PATH_API_IP`, `PATH_MIGRATE_IP`, `PATH_CADDY_IP`, and `PATH_EDGE_IP` together. Pick five distinct IPv4 service addresses outside the dynamic range and leave the gateway available. The default dynamic range is `172.31.242.128/25`. Recreate the Compose network after changing these settings.

The ClickHouse migration user uses SHA-256 authentication and accepts connections from the migrator's fixed IP or IPv4 loopback. The migrator provisions `path_ingest` for inserts and `path_query` for read-only queries. Each account accepts connections only from its service's fixed IPv4 address. The query profile caps each query at 15 seconds and 512 MiB.

The migrator uses the Postgres admin credentials to create the API's `path_api` login. Set a separate `POSTGRES_API_PASSWORD` in `deploy/.env`. The API currently only checks connectivity, so its login has no application table grants or schema creation privileges. Postgres and MinIO each have a 512 MiB container memory limit. The migrator and HAProxy each have a 128 MiB limit.

## Edge and VPS firewall

HAProxy tracks active TCP connections, with a ceiling of 256 per IPv4 source or IPv6 /64 and 2,048 total. Overflow connections close before reaching Caddy. HAProxy passes the socket source in PROXY v2. Caddy accepts PROXY metadata only from `PATH_EDGE_IP` and replaces the collector's `X-Forwarded-For` with the resolved client address. Only HAProxy publishes a host port. Stock Caddy has a five-second header timeout, a 30-second keep-alive idle timeout, a 512 MiB container limit, and a 410 MiB Go memory target. The collector controls upload progress.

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

`PATH_WRITE_KEYS` takes comma-separated, distinct Bearer tokens of at least 32 characters. Treat these keys as public because they ship in mobile apps.

A batch accepts 1–2,000 events and at most 10,000,000 uncompressed bytes. Gzip requests may send up to 11,000,000 compressed bytes and expand to at most the greater of 64 KiB or 50 times the wire size, subject to the same uncompressed limit. Exceeding the ratio returns HTTP 413 with a reason. A missing `Content-Length` returns HTTP 411. An invalid envelope returns HTTP 400. The response contains one result for each input index in order. A valid event ID yields `accepted`. An invalid event or event ID yields `drop` with a reason. The collector accepts unknown fields.

`PATH_BATCH_DECODE_BUDGET_BYTES` defaults to 80,000,000 bytes with a minimum of 26,250,000 bytes. Headers do not reserve body capacity. The collector charges wire bytes as it reads them and gzip bytes as it decodes them, then releases the charge when the request finishes. Requests with a declared wire size or combined charge above 256 KiB share at most 80% of the budget.

A single IPv4 address or IPv6 /64 can hold at most 1/32 of the total budget at a time, or 2,500,000 bytes by default. This also bounds the size of an individual request and counts both wire and decoded bytes for gzip. Each client can start 20 batches per second with a burst of 40. `PATH_BATCH_MAX_IN_FLIGHT_PER_IP` defaults to 64 as a backstop. Devices sharing a public IP also share these allowances. Reaching any admission limit returns HTTP 429 with `Retry-After: 1`.

Uploads start with ten seconds of time credit. Each KiB received adds a second of credit, capped at ten seconds, so a rate below 1 KiB/s spends credit. When the credit runs out, the collector returns HTTP 408. The overall upload deadline is still the declared wire size divided by 2 KiB/s, with a 30-second minimum and a 120-second maximum. After HTTP 408 or 429, SDKs should shrink the next batch and retry with backoff and jitter. Honor `Retry-After` as the minimum delay when present.

The collector requires a finite `GOMEMLIMIT` and caps the decode budget at one quarter of that limit. Measurements reported for the scaffold put peak resident memory at about 3.6 bytes per charged byte, including buffer copies and JSON decoding. Compose sets a 384 MiB Go limit, a 512 MiB container memory limit, and a two-CPU cap.

Successful batches include `X-Path-Ingest: dry-run`. Dry-run acceptance leaves ClickHouse empty. Replay ingestion returns HTTP 501. `GET /v1/config` requires a Bearer token and `app_version`. The response disables replay and supports ETag revalidation.

## Migrations

Compose waits for the databases to be reachable, runs `migrate`, then starts the collector and API after it exits successfully. The runner records the version and SHA-256 of each file in ClickHouse `path_migrations.versions` and PostgreSQL `public.path_schema_migrations`. A changed file, a legacy ledger row without a checksum, or an applied version newer than the last bundled migration stops the runner.

Append a consecutively numbered SQL file for schema changes. Git normalizes migration files to LF so their checksums survive cross-platform checkouts. PostgreSQL applies SQL and records versions in a transaction. ClickHouse executes statements separated by a line containing `-- path:statement`. Keep each ClickHouse statement safe to replay after partial application.

The pre-release ClickHouse `0001_init.sql` was edited in place to add a primary key prefix for `events`. Reset disposable volumes created from the earlier scaffold before trying this schema. Ordinary ClickHouse queries can count duplicates twice until merge. `FINAL` deduplicates matching sort keys and cannot use the `by_person` projection.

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

- Timestamp clamping, clock-skew correction, and per-project TTL.
- Choosing JSON or String for ClickHouse event properties.
- Per-key rate limiting and per-project ETags.
- Image digest pinning through Renovate.
- Replacing bundled MinIO with Garage or SeaweedFS and adding an external S3 endpoint setting.
