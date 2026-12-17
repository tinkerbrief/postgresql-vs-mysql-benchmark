#!/usr/bin/env bash
# Additional point-read preflight at the highest proposed concurrency.
set -euo pipefail
set +x
umask 077
cd "$(dirname "$0")/.."
set -a
. ./.env.lab
set +a
[[ "$DB_CPUSET" == 0-1 && "$CLIENT_CPUSET" == 2-3 ]] || { echo 'unexpected CPU sets' >&2; exit 2; }
[[ "$MYSQL_IMAGE" == art015/mysql:9.7.4.1-debian13-r2 ]] || exit 2
[[ "$(docker image inspect "$MYSQL_IMAGE" --format '{{.Id}}')" == "$MYSQL_IMAGE_ID" ]] || exit 2
out=results/capacity-02
[[ ! -e "$out" ]] || { echo 'capacity evidence already exists' >&2; exit 2; }
mkdir -p "$out"/{raw,metrics,logs}
compose=(docker compose --env-file .env.lab -f compose.yaml -p art015)
test -z "$("${compose[@]}" ps --status running -q)"
cleanup() { "${compose[@]}" stop postgres mysql >/dev/null 2>&1 || true; }
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
run=100
for engine in postgres mysql; do
  run=$((run+1))
  python3 scripts/resource_gate.py --path . --out "$out/metrics/$engine-before.json" --stage "capacity_${engine}_before" --min-mem-bytes 3221225472
  "${compose[@]}" up -d --wait --wait-timeout 180 "$engine" >/dev/null
  python3 scripts/resource_gate.py --path . --out "$out/metrics/$engine-after.json" --stage "capacity_${engine}_after" --min-mem-bytes 1073741824
  container=art015-postgres
  [[ "$engine" == mysql ]] && container=art015-mysql-debian13
  base="${engine}_point_c32_r1_run${run}"
  GOMAXPROCS=2 taskset -c "$CLIENT_CPUSET" ./bin/art015-dbbench bench --engine "$engine" --workload point --concurrency 32 --warmup-sec 10 --duration-sec 20 --repetition 1 --run-id "$run" --seed 15015 --out-dir "$out/raw" > "$out/logs/$base.log" 2>&1 &
  bp=$!
  python3 scripts/host_metrics.py --pid "$bp" --out "$out/metrics/${base}_host.jsonl" --duration 65 --min-mem-available-bytes 1073741824 > "$out/logs/$base-host.log" 2>&1 &
  hp=$!
  started=0
  for _ in $(seq 1 180); do
    if grep -q 'measurement start ' "$out/logs/$base.log"; then started=1; break; fi
    kill -0 "$bp" 2>/dev/null || break
    sleep 1
  done
  [[ "$started" == 1 ]] || { kill -TERM "$hp" 2>/dev/null || true; wait "$hp" || true; wait "$bp" || true; exit 1; }
  scripts/cgroup_sampler.sh "$container" "$out/metrics/${base}_database_cgroup.csv" 35 1 > "$out/logs/$base-cgroup.log" 2>&1 &
  cp=$!
  rc=0
  wait "$bp" || rc=$?
  kill -TERM "$cp" "$hp" 2>/dev/null || true
  wait "$cp" || true
  wait "$hp" || true
  "${compose[@]}" stop "$engine" >/dev/null
  [[ "$rc" == 0 ]] || exit "$rc"
done
python3 scripts/recompute.py --input "$out/raw" --out "$out/recomputed.csv" --report "$out/recomputation.json"
python3 scripts/validate_matrix.py --input "$out/raw" --out "$out/matrix_validation.json" --reps 1 --concurrency 32 --workloads point --expected-cells 2 --recomputation "$out/recomputation.json" --require-zero-errors
