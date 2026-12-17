#!/usr/bin/env bash
# Initialize only the registered, empty ART-015 MySQL database. Never erase a volume.
set -euo pipefail
set +x
umask 077
cd "$(dirname "$0")/.."
[[ -r .env.lab ]] || { echo 'missing protected .env.lab' >&2; exit 2; }
set -a
. ./.env.lab
set +a
[[ "${MYSQL_IMAGE:-}" == art015/mysql:9.7.4.1-debian13-r2 ]] || { echo 'unexpected MySQL image reference' >&2; exit 2; }
[[ "${MYSQL_IMAGE_ID:-}" =~ ^sha256:[0-9a-f]{64}$ ]] || { echo 'missing MySQL image ID' >&2; exit 2; }
[[ "$(docker image inspect "$MYSQL_IMAGE" --format '{{.Id}}')" == "$MYSQL_IMAGE_ID" ]] || { echo 'MySQL image ID mismatch' >&2; exit 2; }
sha256sum -c evidence/images/mysql-9.7.4.1-debian13-r2.tar.gz.sha256
compose=(docker compose --env-file .env.lab -f compose.yaml -p art015)
if [[ -n "$("${compose[@]}" ps --status running -q)" ]]; then
  echo 'an ART-015 service is already running; stop it before setup' >&2
  exit 2
fi
mkdir -p evidence/{preflight,service-logs,setup,seed,check,config,versions,plans}
python3 scripts/resource_gate.py --path . --out evidence/preflight/setup-mysql-debian-before.json --stage setup_mysql_debian_before --min-mem-bytes 3221225472
cleanup() {
  docker logs art015-mysql-debian13 > evidence/service-logs/mysql-debian13-r2-startup.log 2>&1 || true
  "${compose[@]}" stop mysql > evidence/service-logs/mysql-debian13-r2-stop.txt 2>&1 || true
}
trap cleanup EXIT
"${compose[@]}" up -d --wait --wait-timeout 180 mysql > evidence/service-logs/mysql-debian13-r2-compose-startup.txt 2>&1
python3 scripts/resource_gate.py --path . --out evidence/preflight/setup-mysql-debian-after.json --stage setup_mysql_debian_after --min-mem-bytes 1073741824
./bin/art015-dbbench init --engine mysql > evidence/setup/mysql-init.txt 2>&1
./bin/art015-dbbench seed --engine mysql > evidence/seed/mysql.json 2> evidence/seed/mysql-seed.log
./bin/art015-dbbench verify --engine mysql > evidence/seed/mysql-baseline-recheck.json
./bin/art015-dbbench check --engine mysql > evidence/check/mysql-rollback.txt
./bin/art015-dbbench config --engine mysql --out evidence/config/mysql-preflight.json > /dev/null
cp evidence/config/mysql-preflight.json evidence/versions/mysql.json
./bin/art015-dbbench explain --engine mysql --out evidence/plans/mysql.txt > /dev/null
python3 scripts/compare_fingerprints.py
echo 'MySQL setup, settings, rollback and cross-engine baseline parity passed.'
