#!/usr/bin/env bash
# Read-only host inventory. Run only after the owner identifies the isolated lab.
set -u
umask 077
printf '%s\n' '=== UTC / hostname / user ==='
date -u +%Y-%m-%dT%H:%M:%SZ
hostname -f 2>/dev/null || hostname
id
printf '%s\n' '=== OS and kernel ==='
uname -a
if [ -r /etc/os-release ]; then cat /etc/os-release; fi
printf '%s\n' '=== CPU topology ==='
lscpu 2>&1 || true
printf '%s\n' '=== Memory ==='
free -h 2>&1 || true
cat /proc/meminfo 2>/dev/null | head -20 || true
printf '%s\n' '=== Load ==='
uptime 2>&1 || true
cat /proc/loadavg 2>/dev/null || true
printf '%s\n' '=== Current working filesystem ==='
pwd -P
df -hT . 2>&1 || df -h . 2>&1 || true
findmnt -T . 2>&1 || true
printf '%s\n' '=== Container runtime ==='
docker version 2>&1 || true
docker compose version 2>&1 || true
docker info 2>&1 || true
printf '%s\n' '=== Existing containers and resource use (read only) ==='
docker ps --no-trunc --format 'table {{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}' 2>&1 || true
docker stats --no-stream --format '{{json .}}' 2>&1 || true
docker system df 2>&1 || true
printf '%s\n' '=== Cgroup / CPU-set availability ==='
cat /sys/fs/cgroup/cpuset.cpus.effective 2>/dev/null || true
cat /sys/fs/cgroup/memory.max 2>/dev/null || true
printf '%s\n' '=== Network interfaces and routes ==='
ip -brief address 2>&1 || true
ip route 2>&1 || true
printf '%s\n' '=== End of read-only preflight ==='
