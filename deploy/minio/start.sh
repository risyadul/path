#!/bin/sh
set -eu

minio server /data --console-address :9001 &
server_pid=$!
stop() {
    kill -TERM "$server_pid" 2>/dev/null || true
    wait "$server_pid" || true
}
trap stop EXIT
trap 'exit 0' INT TERM

attempts=0
until wget -q -T 2 -O /dev/null http://127.0.0.1:9000/minio/health/live; do
    attempts=$((attempts + 1))
    if [ "$attempts" -ge 30 ] || ! kill -0 "$server_pid" 2>/dev/null; then
        echo "MinIO failed to start" >&2
        exit 1
    fi
    sleep 1
done

mc alias set local http://127.0.0.1:9000 "$MINIO_ROOT_USER" "$MINIO_ROOT_PASSWORD"
mc mb --ignore-existing local/path-replay
wait "$server_pid"
