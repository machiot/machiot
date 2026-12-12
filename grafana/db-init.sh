#!/bin/sh
set -eu
i=0
until [ "$(psql -tAc "SELECT count(*) FROM orgs WHERE is_default AND to_regproc('iotd_bind_reader') IS NOT NULL" 2>/dev/null)" = "1" ]; do
  i=$((i + 1))
  if [ "$i" -ge 90 ]; then
    echo "grafana-db-init: no default organisation after 180 s; is machiotd running?" >&2
    exit 1
  fi
  sleep 2
done
psql -v ON_ERROR_STOP=1 -v pw="$MACHIOT_GRAFANA_DB_PASSWORD" <<'SQL'
SELECT id AS org FROM orgs WHERE is_default \gset
CALL iotd_bind_reader(:'org');
ALTER ROLE iotd_reader LOGIN PASSWORD :'pw';
SQL
echo "grafana-db-init: iotd_reader bound to $(psql -tAc 'SELECT iotd_reader_org()')"
