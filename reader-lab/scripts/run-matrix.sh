#!/usr/bin/env bash
# Run smoke or full paired matrix only after explicit isolated-host preflight.
set -euo pipefail
set +x
umask 077
MODE="${1:-}"
if [[ "$MODE" != smoke && "$MODE" != full ]]; then
  echo "usage: scripts/run-matrix.sh smoke|full" >&2
  exit 2
fi
SCRIPT_DIR="$(cd -- "$(dirname -- "$0")" && pwd -P)"
LAB_DIR="$(cd -- "$SCRIPT_DIR/.." && pwd -P)"
cd "$LAB_DIR"
ENV_FILE="$LAB_DIR/.env.lab"
if [[ ! -r "$ENV_FILE" ]]; then echo "missing protected .env.lab" >&2; exit 2; fi
set -a
. "$ENV_FILE"
set +a

for name in PG_DSN MYSQL_DSN PG_IMAGE MYSQL_IMAGE MYSQL_IMAGE_ID DB_CPUSET CLIENT_CPUSET DB_MEMORY MAX_CONNECTIONS POSTGRES_PASSWORD MYSQL_PASSWORD MYSQL_ROOT_PASSWORD; do
  if [[ -z "${!name:-}" || "${!name}" == *REPLACE* || "${!name}" == *SET_AFTER* ]]; then
    echo "required lab value is unset or still a placeholder: $name" >&2
    exit 2
  fi
done
if [[ ! "$PG_IMAGE" =~ ^postgres:19\.0@sha256:[0-9a-f]{64}$ ]]; then echo "PG_IMAGE must be the verified postgres:19.0@sha256 digest" >&2; exit 2; fi
if [[ "$MYSQL_IMAGE" != art015/mysql:9.7.4.1-debian13-r2 ]]; then echo "MYSQL_IMAGE must name the registered local Debian 13 package image" >&2; exit 2; fi
if [[ ! "$MYSQL_IMAGE_ID" =~ ^sha256:[0-9a-f]{64}$ ]]; then echo "MYSQL_IMAGE_ID must be the recorded image ID from the build evidence" >&2; exit 2; fi
if ! command -v taskset >/dev/null 2>&1; then echo "taskset is required to keep the load generator on its preflight CPU set" >&2; exit 2; fi

python3 - "$DB_CPUSET" "$CLIENT_CPUSET" <<'PY'
import os, sys
def expand(spec):
    out=set()
    for token in spec.split(','):
        if '-' in token:
            a,b=map(int,token.split('-',1)); out.update(range(a,b+1))
        else: out.add(int(token))
    return out
db, client = expand(sys.argv[1]), expand(sys.argv[2])
allowed = set(os.sched_getaffinity(0))
if db & client: raise SystemExit("database and client CPU sets overlap")
if not db or not client or not (db | client) <= allowed: raise SystemExit("CPU sets are empty or outside the allowed host CPU set")
PY

PREFLIGHT="$LAB_DIR/evidence/preflight/lab-host.json"
if [[ ! -f "$PREFLIGHT" ]] || ! python3 - "$PREFLIGHT" <<'PY'
import json,sys
try: d=json.load(open(sys.argv[1]))
except Exception: raise SystemExit(1)
raise SystemExit(0 if d.get("status")=="passed" and d.get("isolated_lab_confirmed") is True and d.get("headroom_passed") is True else 1)
PY
then
  echo "read-only host preflight is not marked passed; no container was started" >&2
  exit 2
fi

MANIFEST="$LAB_DIR/run-manifest.json"
if [[ "$MODE" == full ]] && ! python3 - "$MANIFEST" <<'PY'
import json,sys
try: d=json.load(open(sys.argv[1]))
except Exception: raise SystemExit(1)
m=d.get("matrix") or {}
raise SystemExit(0 if d.get("matrix_frozen") is True and d.get("smoke_gate")=="passed" and m.get("cells")==72 else 1)
PY
then
  echo "full matrix requires a frozen 72-cell plan and a passing smoke gate in run-manifest.json" >&2
  exit 2
fi

if [[ "$MODE" == full ]]; then
  python3 scripts/plan.py --check-manifest
fi

RESULT_LABEL="${ART015_RUN_LABEL:-$MODE}"
if [[ "$MODE" == smoke ]]; then
  [[ "$RESULT_LABEL" =~ ^smoke(-[0-9]{2})?$ ]] || { echo 'invalid smoke result label' >&2; exit 2; }
else
  [[ "$RESULT_LABEL" == full ]] || { echo 'invalid full result label' >&2; exit 2; }
fi

if [[ -d "results/$RESULT_LABEL" ]] && [[ -n "$(find "results/$RESULT_LABEL" -mindepth 1 -print -quit)" ]]; then
  echo "results/$RESULT_LABEL already contains evidence; preserve it and use a new lab workspace for a rerun" >&2
  exit 2
fi

mkdir -p "results/$RESULT_LABEL/raw" "results/$RESULT_LABEL/logs" "results/$RESULT_LABEL/metrics" evidence/images evidence/config evidence/check evidence/plans evidence/seed evidence/service-logs evidence/preflight
mkdir -p bin
export GOCACHE="${GOCACHE:-$LAB_DIR/.gocache}"
if command -v go >/dev/null 2>&1; then
  env GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0 go -C harness build -trimpath -buildvcs=false -o ../bin/art015-dbbench .
else
  if [[ ! -x "$LAB_DIR/bin/art015-dbbench" || ! -f "$LAB_DIR/bin/art015-dbbench.sha256" ]]; then
    echo "Go is unavailable and the checksum-verified Linux harness binary is missing" >&2
    exit 2
  fi
  (cd "$LAB_DIR" && sha256sum -c bin/art015-dbbench.sha256)
fi
BIN="$LAB_DIR/bin/art015-dbbench"
COMPOSE=(docker compose --env-file "$ENV_FILE" -f "$LAB_DIR/compose.yaml" -p art015)
cleanup_services() { "${COMPOSE[@]}" stop postgres mysql >/dev/null 2>&1 || true; }
trap cleanup_services EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

engine_container() {
  if [[ "$1" == mysql ]]; then
    printf '%s\n' 'art015-mysql-debian13'
  else
    printf 'art015-%s\n' "$1"
  fi
}

require_image_available() {
  local engine="$1" image="$2" observed expected
  local output="evidence/images/${engine}-precheck.json"
  docker image inspect "$image" --format '{"image_id":{{json .Id}},"repo_digests":{{json .RepoDigests}}}' > "$output"
  if [[ "$engine" == postgres ]]; then
    expected="${image##*@}"
    grep -q "$expected" "$output" || { echo "pulled image digest does not match configured postgres digest" >&2; return 1; }
  else
    observed="$(docker image inspect "$image" --format '{{.Id}}')"
    [[ "$observed" == "$MYSQL_IMAGE_ID" ]] || { echo "local MySQL image ID does not match the registered build image ID" >&2; return 1; }
  fi
}

# Pull PostgreSQL by its immutable registry digest; MySQL is a locally built,
# pinned image whose exact image ID and archived image hash are retained.
docker pull "$PG_IMAGE" > evidence/images/postgres-pull.txt 2>&1
require_image_available postgres "$PG_IMAGE"
require_image_available mysql "$MYSQL_IMAGE"

wait_healthy() {
  local engine="$1" container status
  container="$(engine_container "$engine")"
  for _ in $(seq 1 90); do
    status="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$container" 2>/dev/null || true)"
    if [[ "$status" == healthy ]]; then return 0; fi
    if [[ "$status" == exited || "$status" == dead ]]; then
      docker logs "$container" > "evidence/service-logs/${engine}-startup-failure.log" 2>&1 || true
      echo "$engine container exited during startup; see evidence/service-logs" >&2
      return 1
    fi
    sleep 2
  done
  docker logs "$container" > "evidence/service-logs/${engine}-startup-timeout.log" 2>&1 || true
  echo "$engine health check timed out" >&2
  return 1
}

resource_gate() {
  local engine="$1" stage="$2" min_mem="$3" stamp="$4"
  local out="evidence/preflight/resource-${MODE}-${engine}-${stage}-${stamp}.json"
  python3 "$SCRIPT_DIR/resource_gate.py" --path "$LAB_DIR" --out "$out" --stage "${engine}_${stage}" --min-mem-bytes "$min_mem"
}

start_engine() {
  local engine="$1" image container
  local stamp
  stamp="$(date -u +%Y%m%dT%H%M%S%N)"
  if ! resource_gate "$engine" before-start 3221225472 "$stamp"; then
    "${COMPOSE[@]}" stop postgres mysql >/dev/null 2>&1 || true
    return 1
  fi
  "${COMPOSE[@]}" stop postgres mysql >/dev/null 2>&1 || true
  if ! "${COMPOSE[@]}" up -d "$engine" >/dev/null; then
    "${COMPOSE[@]}" stop postgres mysql >/dev/null 2>&1 || true
    return 1
  fi
  if ! wait_healthy "$engine"; then
    "${COMPOSE[@]}" stop postgres mysql >/dev/null 2>&1 || true
    return 1
  fi
  if ! resource_gate "$engine" after-start 1073741824 "$stamp"; then
    "${COMPOSE[@]}" stop postgres mysql >/dev/null 2>&1 || true
    return 1
  fi
  if [[ "$engine" == postgres ]]; then image="$PG_IMAGE"; else image="$MYSQL_IMAGE"; fi
  require_image_available "$engine" "$image"
  container="$(engine_container "$engine")"
  {
    printf '{"captured_at_utc":"%s","engine":"%s","reference":"%s",' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$engine" "$image"
    printf '"container_image_id":"%s",' "$(docker inspect -f '{{.Image}}' "$container")"
    printf '"configured_image_reference":"%s"' "$(docker inspect -f '{{.Config.Image}}' "$container")"
    if [[ "$engine" == mysql ]]; then printf ',"expected_image_id":"%s"' "$MYSQL_IMAGE_ID"; fi
    printf '}\n'
  } > "evidence/images/${engine}-running.json"
  docker logs "$container" > "evidence/service-logs/${engine}-startup.log" 2>&1 || true
}

for engine in postgres mysql; do
  start_engine "$engine"
  mkdir -p "evidence/statistics/$RESULT_LABEL"
  "$SCRIPT_DIR/analyze.sh" "$engine" > "evidence/statistics/$RESULT_LABEL/${engine}.txt" 2>&1 || { echo "$engine statistics refresh failed" >&2; exit 1; }
  if grep -Eiq '(^|[[:space:]])(error|failed)([[:space:]]|$)' "evidence/statistics/$RESULT_LABEL/${engine}.txt"; then
    echo "$engine statistics refresh reported an error" >&2; exit 1
  fi
  "$BIN" verify --engine "$engine" > "evidence/seed/${engine}-preflight.json"
  "$BIN" check --engine "$engine" > "evidence/check/${engine}-rollback.txt"
  "$BIN" config --engine "$engine" --out "evidence/config/${engine}-preflight.json" > /dev/null
  "$BIN" explain --engine "$engine" --out "evidence/plans/${engine}.txt" > /dev/null
done
"${COMPOSE[@]}" stop postgres mysql >/dev/null 2>&1 || true
python3 scripts/compare_fingerprints.py --out evidence/seed/fingerprint-comparison.json

if [[ "$MODE" == smoke ]]; then
  repetitions=(1); concurrency=(1 8); warmup=10; duration=10
else
  repetitions=(1 2 3); concurrency=(1 8 32); warmup=20; duration=60
fi
workloads=(point join order mixed)
failed_runs=0
run_id=0

run_one() {
  local engine="$1" workload="$2" c="$3" rep="$4" seed="$5"
  local container
  container="$(engine_container "$engine")"
  local base="${engine}_${workload}_c${c}_r${rep}_run${run_id}"
  local out="results/$RESULT_LABEL/raw" logpath="results/$RESULT_LABEL/logs/${base}.log"
  local mbase="results/$RESULT_LABEL/metrics/${base}"
  local host_pid=""
  start_engine "$engine" || return 1
  GOMAXPROCS=2 taskset -c "$CLIENT_CPUSET" "$BIN" bench --engine "$engine" --workload "$workload" --concurrency "$c" --warmup-sec "$warmup" --duration-sec "$duration" --repetition "$rep" --run-id "$run_id" --seed "$seed" --out-dir "$out" > "$logpath" 2>&1 &
  local bench_pid=$!
  python3 "$SCRIPT_DIR/host_metrics.py" --pid "$bench_pid" --out "${mbase}_host.jsonl" --duration "$((warmup+duration+30))" --min-mem-available-bytes 1073741824 > "${mbase}_host-sampler.log" 2>&1 &
  host_pid=$!
  local started=0
  for _ in $(seq 1 900); do
    if grep -q 'measurement start ' "$logpath" 2>/dev/null; then started=1; break; fi
    if ! kill -0 "$bench_pid" 2>/dev/null; then break; fi
    sleep 1
  done
  local sample_pid=""
  if [[ "$started" == 1 ]]; then
    "$SCRIPT_DIR/cgroup_sampler.sh" "$container" "${mbase}_database_cgroup.csv" "$((duration+15))" 1 > "${mbase}_cgroup-sampler.log" 2>&1 &
    sample_pid=$!
  fi
  local command_status=0
  set +e
  wait "$bench_pid"
  command_status=$?
  set -e
  if [[ -n "$sample_pid" ]]; then kill -TERM "$sample_pid" 2>/dev/null || true; wait "$sample_pid" 2>/dev/null || true; fi
  if [[ -n "$host_pid" ]]; then kill -TERM "$host_pid" 2>/dev/null || true; wait "$host_pid" 2>/dev/null || true; fi
  if [[ "$started" != 1 ]]; then echo "no measured phase start marker for $base" >&2; return 1; fi
  return "$command_status"
}

for rep in "${repetitions[@]}"; do
  for workload_index in "${!workloads[@]}"; do
    workload="${workloads[$workload_index]}"
    for c in "${concurrency[@]}"; do
      seed=$((15015 + rep * 100000 + workload_index * 100 + c))
      # Alternate the first engine for every paired workload/concurrency block.
      c_index=0
      for level in "${concurrency[@]}"; do
        [[ "$level" == "$c" ]] && break
        c_index=$((c_index + 1))
      done
      block_index=$(( (rep - 1) * ${#workloads[@]} * ${#concurrency[@]} + workload_index * ${#concurrency[@]} + c_index ))
      if (( block_index % 2 == 1 )); then engines=(mysql postgres); else engines=(postgres mysql); fi
      for engine in "${engines[@]}"; do
        run_id=$((run_id + 1))
        if ! run_one "$engine" "$workload" "$c" "$rep" "$seed"; then
          failed_runs=$((failed_runs + 1))
          echo "run failed or requires triage: rep=$rep engine=$engine workload=$workload concurrency=$c run_id=$run_id" >&2
        fi
      done
    done
  done
done
"${COMPOSE[@]}" stop postgres mysql >/dev/null 2>&1 || true

if [[ "$MODE" == smoke ]]; then
  python3 scripts/recompute.py --input results/$RESULT_LABEL/raw --out results/$RESULT_LABEL/recomputed.csv --report results/$RESULT_LABEL/recomputation.json || failed_runs=$((failed_runs + 1))
  python3 scripts/validate_matrix.py --input results/$RESULT_LABEL/raw --out results/$RESULT_LABEL/matrix_validation.json --reps 1 --concurrency 1,8 --workloads point,join,order,mixed --expected-cells 16 --recomputation results/$RESULT_LABEL/recomputation.json --require-zero-errors || failed_runs=$((failed_runs + 1))
else
  python3 scripts/recompute.py --input results/full/raw --out results/full/recomputed.csv --report results/full/recomputation.json || failed_runs=$((failed_runs + 1))
  python3 scripts/validate_matrix.py --input results/full/raw --out results/full/matrix_validation.json --reps 3 --concurrency 1,8,32 --workloads point,join,order,mixed --expected-cells 72 --recomputation results/full/recomputation.json || failed_runs=$((failed_runs + 1))
  python3 scripts/plan.py --check-results || failed_runs=$((failed_runs + 1))
fi
echo "matrix run sequence finished; failed/incomplete commands=${failed_runs}"
[[ "$failed_runs" -eq 0 ]]
