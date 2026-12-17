#!/usr/bin/env bash
set -euo pipefail
umask 077

datadir="${MYSQL_DATADIR:-/var/lib/mysql}"
socket="/run/mysqld/art015-init.sock"
pidfile="/run/mysqld/art015-init.pid"
sql_file="/run/mysqld/art015-init.sql"
root_option_file="/run/mysqld/art015-root.cnf"

validate_identifier() {
  [[ "$1" =~ ^[A-Za-z0-9_]+$ ]]
}

stop_init_server() {
  local pid="${init_server_pid:-}"
  if [[ -n "$pid" ]]; then
    kill -TERM "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
    unset init_server_pid
  fi
  rm -f "$socket" "$pidfile" "$sql_file" "$root_option_file"
}

mkdir -p "$datadir" /run/mysqld
chown mysql:mysql "$datadir" /run/mysqld

if [[ ! -d "$datadir/mysql" ]]; then
  for name in MYSQL_DATABASE MYSQL_USER MYSQL_PASSWORD MYSQL_ROOT_PASSWORD; do
    if [[ -z "${!name:-}" ]]; then
      echo "missing required MySQL initialization variable: $name" >&2
      exit 2
    fi
  done
  validate_identifier "$MYSQL_DATABASE" || { echo "MYSQL_DATABASE must use letters, digits, or underscore" >&2; exit 2; }
  validate_identifier "$MYSQL_USER" || { echo "MYSQL_USER must use letters, digits, or underscore" >&2; exit 2; }
  [[ "$MYSQL_PASSWORD" =~ ^[A-Fa-f0-9]{32,}$ ]] || { echo "MYSQL_PASSWORD must be a generated hexadecimal lab secret" >&2; exit 2; }
  [[ "$MYSQL_ROOT_PASSWORD" =~ ^[A-Fa-f0-9]{32,}$ ]] || { echo "MYSQL_ROOT_PASSWORD must be a generated hexadecimal lab secret" >&2; exit 2; }

  mysqld --no-defaults --container-aware=ON --innodb-numa-interleave=OFF --initialize-insecure --user=mysql --basedir=/usr --datadir="$datadir"
  mysqld --no-defaults --container-aware=ON --innodb-numa-interleave=OFF --user=mysql --basedir=/usr --datadir="$datadir" \
    --socket="$socket" --pid-file="$pidfile" --skip-networking --skip-log-error "$@" &
  init_server_pid=$!
  trap stop_init_server EXIT INT TERM

  ready=0
  for _ in $(seq 1 90); do
    if mysqladmin --no-defaults --protocol=socket --socket="$socket" -uroot ping --silent >/dev/null 2>&1; then
      ready=1
      break
    fi
    if ! kill -0 "$init_server_pid" 2>/dev/null; then
      wait "$init_server_pid"
      echo "MySQL initialization server exited before becoming ready" >&2
      exit 1
    fi
    sleep 1
  done
  if [[ "$ready" != 1 ]]; then
    echo "MySQL initialization server did not become ready within 90 seconds" >&2
    exit 1
  fi

  cat > "$sql_file" <<SQL
ALTER USER 'root'@'localhost' IDENTIFIED BY '${MYSQL_ROOT_PASSWORD}';
CREATE DATABASE \`${MYSQL_DATABASE}\`;
CREATE USER '${MYSQL_USER}'@'%' IDENTIFIED BY '${MYSQL_PASSWORD}';
GRANT ALL PRIVILEGES ON \`${MYSQL_DATABASE}\`.* TO '${MYSQL_USER}'@'%';
SQL
  mysql --no-defaults --protocol=socket --socket="$socket" -uroot < "$sql_file"
  cat > "$root_option_file" <<CNF
[client]
user=root
password=${MYSQL_ROOT_PASSWORD}
protocol=socket
socket=${socket}
CNF
  mysqladmin --defaults-extra-file="$root_option_file" shutdown
  wait "$init_server_pid"
  unset init_server_pid
  rm -f "$socket" "$pidfile" "$sql_file" "$root_option_file"
  trap - EXIT INT TERM
fi

exec mysqld --no-defaults --user=mysql --basedir=/usr --datadir="$datadir" \
  --socket=/run/mysqld/mysqld.sock --pid-file=/run/mysqld/mysqld.pid "$@"
