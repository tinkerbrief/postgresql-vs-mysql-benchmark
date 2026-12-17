#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
base_image="debian:13-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0"
out="evidence/service-logs/mysql-compat-probe.txt"
mkdir -p "$(dirname "$out")"

docker run --rm -i --pull=never --cpuset-cpus 0-1 --memory 2g --memory-swap 2g \
  "$base_image" /bin/sh -s 2>&1 <<'PROBE' | tee "$out"
set -eu
export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get install -y --no-install-recommends ca-certificates curl gnupg
curl -fsSL https://repo.mysql.com/RPM-GPG-KEY-mysql-2025 -o /tmp/mysql-release-key.asc
gpg --show-keys --with-fingerprint /tmp/mysql-release-key.asc | grep -F 'BCA4 3417 C3B4 85DD 128E  C6D4 B7B3 B788 A8D3 785C'
install -d -m 0755 /etc/apt/keyrings
gpg --dearmor --output /etc/apt/keyrings/mysql.gpg /tmp/mysql-release-key.asc
printf '%s\n' 'deb [arch=amd64 signed-by=/etc/apt/keyrings/mysql.gpg] https://repo.mysql.com/apt/debian/ trixie mysql-9.7-lts' > /etc/apt/sources.list.d/mysql.list
apt-get update
MYSQL_VERSION=9.7.4.1-1debian13
printf '%s\n' 'exit 101' > /usr/sbin/policy-rc.d
chmod 0755 /usr/sbin/policy-rc.d
apt-get install -y --no-install-recommends "mysql-community-server=$MYSQL_VERSION"
printf '\n-- platform and package versions --\n'
cat /etc/os-release
dpkg-query -W -f='${Package} ${Version} ${Architecture}\n' mysql-community-server mysql-community-server-core mysql-community-client-core
mysqld --version
install -d -o mysql -g mysql /var/lib/mysql-probe /run/mysqld
mysqld --no-defaults --container-aware=ON --innodb-numa-interleave=OFF --initialize-insecure --user=mysql --basedir=/usr --datadir=/var/lib/mysql-probe
mysqld --no-defaults --container-aware=ON --innodb-numa-interleave=OFF --user=mysql --basedir=/usr --datadir=/var/lib/mysql-probe --socket=/tmp/art015-probe.sock --pid-file=/tmp/art015-probe.pid --skip-networking --skip-log-error &
server_pid=$!
cleanup() {
  kill -TERM "$server_pid" 2>/dev/null || true
  wait "$server_pid" 2>/dev/null || true
}
trap cleanup EXIT INT TERM
for attempt in $(seq 1 60); do
  if mysqladmin --no-defaults --socket=/tmp/art015-probe.sock -uroot ping --silent >/dev/null 2>&1; then
    break
  fi
  if ! kill -0 "$server_pid" 2>/dev/null; then
    cat /var/lib/mysql-probe/*.err /tmp/art015-probe.err 2>/dev/null || true
    wait "$server_pid"
  fi
  sleep 1
done
mysql --no-defaults --socket=/tmp/art015-probe.sock -uroot -Nse 'SELECT VERSION(), @@transaction_isolation, @@innodb_flush_log_at_trx_commit, @@innodb_doublewrite, @@container_aware, @@innodb_numa_interleave'
printf '%s\n' 'compatibility_probe=PASS initialized=1 started=1 stopped=via_trap'
PROBE
