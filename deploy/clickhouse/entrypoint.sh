#!/bin/bash
set -euo pipefail

if [[ ! ${CLICKHOUSE_USER:-} =~ ^[a-zA-Z_][a-zA-Z_0-9]*$ ||
      $CLICKHOUSE_USER == default || $CLICKHOUSE_USER == path_ingest || $CLICKHOUSE_USER == path_query ||
      $CLICKHOUSE_USER == path_parity ]]; then
    echo 'Invalid ClickHouse migration user' >&2
    exit 1
fi
: "${CLICKHOUSE_PASSWORD:?set the ClickHouse migration password}"
if [[ ! ${PATH_MIGRATE_IP:-} =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]]; then
    echo 'PATH_MIGRATE_IP must be an IPv4 address' >&2
    exit 1
fi

digest=$(printf '%s' "$CLICKHOUSE_PASSWORD" | sha256sum)
umask 077
cat > /etc/clickhouse-server/users.d/path-admin.xml <<XML
<clickhouse>
    <users>
        <default remove="remove" />
        <$CLICKHOUSE_USER>
            <password_sha256_hex>${digest%% *}</password_sha256_hex>
            <networks>
                <ip>$PATH_MIGRATE_IP/32</ip>
                <ip>127.0.0.1/32</ip>
            </networks>
            <profile>default</profile>
            <quota>default</quota>
            <access_management>1</access_management>
        </$CLICKHOUSE_USER>
    </users>
</clickhouse>
XML
chown clickhouse:clickhouse /etc/clickhouse-server/users.d/path-admin.xml

export CLICKHOUSE_SKIP_USER_SETUP=1
exec /entrypoint.sh "$@"
