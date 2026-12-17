#!/usr/bin/env bash
# Low-overhead one-second sampler for the active ART-015 database container.
set -uo pipefail
trap 'exit 0' INT TERM
container="${1:?usage: cgroup_sampler.sh <container> <outfile> <duration_sec> [interval_sec]}"
out="${2:?outfile required}"
dur="${3:?duration required}"
iv="${4:-1}"
cg=""

for _ in 1 2 3 4 5 6; do
  pid="$(docker inspect -f '{{.State.Pid}}' "$container" 2>/dev/null || echo 0)"
  if [ "${pid:-0}" -gt 0 ] 2>/dev/null; then
    rel="$(awk -F: '$1=="0"{print $3; exit}' "/proc/${pid}/cgroup" 2>/dev/null || true)"
    if [ -n "${rel:-}" ] && [ -d "/sys/fs/cgroup${rel}" ]; then cg="/sys/fs/cgroup${rel}"; break; fi
    rel="$(awk -F: '$2 ~ /(^|,)cpu(,|$)|cpuacct/ {print $3; exit}' "/proc/${pid}/cgroup" 2>/dev/null || true)"
    if [ -n "${rel:-}" ] && [ -d "/sys/fs/cgroup/cpu,cpuacct${rel}" ]; then cg="/sys/fs/cgroup/cpu,cpuacct${rel}"; break; fi
  fi
  sleep 0.5
done

mkdir -p "$(dirname "$out")"
printf '%s\n' 'sampler_ts_iso,sampler_ts_unix,elapsed_s,cpu_usage_usec,nr_periods,nr_throttled,throttled_usec,memory_current_bytes,memory_peak_bytes,memory_max_bytes,io_rbytes,io_wbytes,cpuset_effective,cgroup_path' > "$out"
read_field() { [ -f "$1" ] && tr -d '\n' < "$1" 2>/dev/null || true; }
stat_field() { [ -f "$1" ] && awk -v k="$2" '$1==k{print $2; exit}' "$1" 2>/dev/null || true; }
io_field() { [ -f "$1" ] && awk -v k="$2" '{for(i=1;i<=NF;i++) if(index($i,k "=")==1) s+=substr($i,length(k)+2)+0} END{print s+0}' "$1" 2>/dev/null || true; }
start="$(date +%s)"
end=$((start + dur))
while [ "$(date +%s)" -lt "$end" ]; do
  now="$(date +%s)"
  iso="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  cpu=""; per=""; thr=""; thu=""; mc=""; mp=""; mm=""; rb=""; wb=""; cs=""
  if [ -n "$cg" ]; then
    cpu="$(stat_field "$cg/cpu.stat" usage_usec)"; per="$(stat_field "$cg/cpu.stat" nr_periods)"
    thr="$(stat_field "$cg/cpu.stat" nr_throttled)"; thu="$(stat_field "$cg/cpu.stat" throttled_usec)"
    mc="$(read_field "$cg/memory.current")"; mp="$(read_field "$cg/memory.peak")"; mm="$(read_field "$cg/memory.max")"
    rb="$(io_field "$cg/io.stat" rbytes)"; wb="$(io_field "$cg/io.stat" wbytes)"; cs="$(read_field "$cg/cpuset.cpus.effective")"
  fi
  printf '%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s\n' "$iso" "$now" "$((now-start))" "$cpu" "$per" "$thr" "$thu" "$mc" "$mp" "$mm" "$rb" "$wb" "$cs" "$cg" >> "$out"
  sleep "$iv"
done
