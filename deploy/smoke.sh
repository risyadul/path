#!/bin/sh
set -eu

compose() {
    docker compose -f docker-compose.yml "$@"
}

published_address=$(compose port edge 8080)
base_url="http://127.0.0.1:${published_address##*:}"
# The migrate job bootstraps this key into Postgres; the collector reads it from there.
key=$(compose config --format json | jq -r '.services.migrate.environment.PATH_BOOTSTRAP_WRITE_KEY // empty')
if [ -z "$key" ]; then
    echo "Set PATH_BOOTSTRAP_PROJECT_ID and PATH_BOOTSTRAP_WRITE_KEY in deploy/.env to run the smoke test" >&2
    exit 1
fi

for path in /healthz /api/healthz; do
    if [ "$(curl -fsS --max-time 10 "$base_url$path")" != "ok" ]; then
        echo "Health check failed at $base_url$path" >&2
        exit 1
    fi
    printf 'OK %s\n' "$path"
done

for path in /readyz /api/readyz; do
    status=$(curl -sS --max-time 10 --output /dev/null --write-out '%{http_code}' "$base_url$path")
    if [ "$status" != 404 ]; then
        echo "Expected HTTP 404 at $base_url$path, got $status" >&2
        exit 1
    fi
    printf 'OK %s (internal only)\n' "$path"
done

temp=$(mktemp -d)
trap 'rm -rf "$temp"' EXIT
printf 'Authorization: Bearer %s\n' "$key" > "$temp/auth"
event_id=019bc460-d002-7000-8000-000000000000
batch_id=019bc460-d001-7000-8000-000000000000
now=$(date -u +%Y-%m-%dT%H:%M:%SZ)
gzip -c > "$temp/batch.gz" <<BATCH
{
  "schema_version": 1,
  "batch_id": "$batch_id",
  "sent_at": "$now",
  "events": [
    {
      "event_id": "$event_id",
      "event": "Smoke test",
      "type": "track",
      "timestamp": "$now",
      "anonymous_id": "c5ec992d-2bcc-401e-ad1a-9ae711549f42",
      "user_id": null,
      "session_id": "019bc460-d003-7000-8000-000000000000",
      "properties": {},
      "screen": {"name": "Home", "seq": 0, "previous": null},
      "context": {
        "app": {"id": "path.smoke", "version": "0.0.0", "build": "dev"},
        "device": {"model": "Smoke", "manufacturer": "Path", "id": "8d7f2f1e-1c1a-4a53-9a43-0d9f3b8a6e01"},
        "os": {"name": "Android", "version": "17"},
        "screen": {"width": 360, "height": 640, "density": 1},
        "network": {"type": "wifi", "carrier": ""},
        "locale": "en-US",
        "sdk": {"name": "smoke", "version": "0.0.0"}
      }
    }
  ]
}
BATCH

curl -fsS --max-time 10 --dump-header "$temp/headers" --output "$temp/response" \
    --header @"$temp/auth" \
    --header 'Content-Type: application/json' \
    --header 'Content-Encoding: gzip' \
    --data-binary @"$temp/batch.gz" \
    "$base_url/v1/batch"

jq -e --arg id "$event_id" '(.results | length) == 1 and .results[0].index == 0 and
    .results[0].status == "accepted" and .results[0].event_id == $id' "$temp/response" >/dev/null
printf 'OK /v1/batch (gzip, accepted)\n'

# Accepted means ClickHouse acknowledged the insert. Reruns reuse the IDs, so
# count distinct events rather than rows.
stored=$(compose exec -T clickhouse sh -c 'clickhouse-client --user "$CLICKHOUSE_USER" --password "$CLICKHOUSE_PASSWORD" \
    --param_id="$1" --query "SELECT uniqExact(event_id) FROM path.events WHERE event_id = {id:UUID}"' sh "$event_id")
if [ "$stored" != 1 ]; then
    echo "Expected the smoke event in ClickHouse, found $stored" >&2
    exit 1
fi
printf 'OK event stored in ClickHouse\n'
