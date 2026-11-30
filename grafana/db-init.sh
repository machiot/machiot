#!/bin/sh
# grafana-db-init (docker-compose.dev.yml): binds iotd_reader to the default organisation and gives it a
# password, so Grafana's datasource can log in. PG* and PGOPTIONS come from
# compose. PGOPTIONS sets app.system=on, so the owner sees orgs through forced RLS.
set -eu
i=0
# machiotd migrates and creates the default organisation when it starts.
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
