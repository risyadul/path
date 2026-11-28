#!/bin/sh
set -eu

compose() {
    docker compose -f docker-compose.yml "$@"
}

published_address=$(compose port edge 8080)
base_url="http://127.0.0.1:${published_address##*:}"
keys=$(compose exec -T collector printenv PATH_WRITE_KEYS)
key=$(printf '%s' "${keys%%,*}" | awk '{$1=$1; print}')
test -n "$key"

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
now=$(date -u +%Y-%m-%dT%H:%M:%SZ)
gzip -c > "$temp/batch.gz" <<BATCH
{
  "schema_version": 1,
  "batch_id": "019bc460-d001-7000-8000-000000000000",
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
        "device": {"model": "Smoke", "manufacturer": "Path", "id": "smoke"},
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

tr -d '\r' < "$temp/headers" | grep -iq '^X-Path-Ingest: dry-run$'
jq -e --arg id "$event_id" '(.results | length) == 1 and .results[0].index == 0 and
    .results[0].status == "accepted" and .results[0].event_id == $id' "$temp/response" >/dev/null
printf 'OK /v1/batch (gzip, accepted, dry-run)\n'
