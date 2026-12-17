#!/usr/bin/env bash
# Refresh statistics for the dedicated database after seeding; engines run sequentially.
set -euo pipefail
set +x
cd "$(dirname "$0")/.."
engine="${1:?postgres or mysql required}"
case "$engine" in
  postgres)
    docker exec art015-postgres psql -X -v ON_ERROR_STOP=1 -U art015 -d art015_lab \
      -c 'ANALYZE customers; ANALYZE products; ANALYZE inventory; ANALYZE orders; ANALYZE order_items; ANALYZE bench_orders; ANALYZE bench_order_items;'
    ;;
  mysql)
    docker exec art015-mysql-debian13 bash -c 'MYSQL_PWD="$MYSQL_PASSWORD" exec mysql -uart015 art015_lab -e "ANALYZE TABLE customers, products, inventory, orders, order_items, bench_orders, bench_order_items"'
    ;;
  *) echo 'expected postgres or mysql' >&2; exit 2 ;;
esac
