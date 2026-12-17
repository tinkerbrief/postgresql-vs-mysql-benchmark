#!/usr/bin/env bash
# Initialize only the empty dedicated ART-015 PostgreSQL database.
set -euo pipefail
set +x
umask 077
cd "$(dirname "$0")/.."
[[ -r .env.lab ]] || { echo 'missing protected .env.lab' >&2; exit 2; }
set -a
. ./.env.lab
set +a
[[ "${PG_IMAGE:-}" =~ ^postgres:19\.0@sha256:[0-9a-f]{64}$ ]] || { echo 'unexpected PostgreSQL image' >&2; exit 2; }
compose=(docker compose --env-file .env.lab -f compose.yaml -p art015)
[[ -z "$("${compose[@]}" ps --status running -q)" ]] || { echo 'an ART-015 service is already running' >&2; exit 2; }
mkdir -p evidence/{preflight,service-logs,setup,seed,check,config,versions,plans,statistics/setup}
python3 scripts/resource_gate.py --path . --out evidence/preflight/setup-postgres-before.json --stage setup_postgres_before --min-mem-bytes 3221225472
cleanup() {
  docker logs art015-postgres > evidence/service-logs/postgres-setup.log 2>&1 || true
  "${compose[@]}" stop postgres > evidence/service-logs/postgres-setup-stop.txt 2>&1 || true
}
trap cleanup EXIT
"${compose[@]}" up -d --wait --wait-timeout 180 postgres > evidence/service-logs/postgres-setup-start.txt 2>&1
python3 scripts/resource_gate.py --path . --out evidence/preflight/setup-postgres-after.json --stage setup_postgres_after --min-mem-bytes 1073741824
./bin/art015-dbbench init --engine postgres > evidence/setup/postgres-init.txt 2>&1
./bin/art015-dbbench seed --engine postgres > evidence/seed/postgres.json 2> evidence/seed/postgres-seed.log
./bin/art015-dbbench verify --engine postgres > evidence/seed/postgres-baseline-recheck.json
./bin/art015-dbbench check --engine postgres > evidence/check/postgres-rollback.txt
scripts/analyze.sh postgres > evidence/statistics/setup/postgres.txt 2>&1
./bin/art015-dbbench config --engine postgres --out evidence/config/postgres-preflight.json > /dev/null
cp evidence/config/postgres-preflight.json evidence/versions/postgres.json
./bin/art015-dbbench explain --engine postgres --out evidence/plans/postgres.txt > /dev/null
echo 'PostgreSQL setup passed.'
