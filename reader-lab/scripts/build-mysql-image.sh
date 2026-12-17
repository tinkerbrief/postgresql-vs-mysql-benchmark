#!/usr/bin/env bash
set -euo pipefail
set +x
umask 077

SCRIPT_DIR="$(cd -- "$(dirname -- "$0")" && pwd -P)"
LAB_DIR="$(cd -- "$SCRIPT_DIR/.." && pwd -P)"
cd "$LAB_DIR"

image='art015/mysql:9.7.4.1-debian13-r2'
mkdir -p evidence/images
python3 scripts/resource_gate.py --path . --out evidence/preflight/mysql-image-build-before.json --stage mysql_image_build_before --min-mem-bytes 3221225472
docker build --pull=false --no-cache --tag "$image" --file mysql/Dockerfile mysql > evidence/images/mysql-debian13-r2-build.log 2>&1
docker run --rm --pull=never --network none --cpuset-cpus 0-1 --memory 2g --memory-swap 2g --entrypoint /bin/sh "$image" -c 'test ! -e /var/lib/mysql/mysql && echo image_datadir_initialized=no' > evidence/images/mysql-debian13-r2-empty-datadir.txt
docker image inspect "$image" > evidence/images/mysql-debian13-r2-image-inspect.json
docker run --rm --pull=never --cpuset-cpus 0-1 --memory 2g --memory-swap 2g --entrypoint /bin/sh "$image" -c 'cat /etc/os-release; dpkg-query -W -f="\${Package} \${Version} \${Architecture}\n"; mysqld --version' \
  > evidence/images/mysql-debian13-r2-packages.txt
docker image inspect "$image" --format '{{.Id}}' > evidence/images/mysql-debian13-r2-image-id.txt
docker image save "$image" | gzip -1 > evidence/images/mysql-9.7.4.1-debian13-r2.tar.gz
sha256sum evidence/images/mysql-9.7.4.1-debian13-r2.tar.gz > evidence/images/mysql-9.7.4.1-debian13-r2.tar.gz.sha256
printf '%s\n' "Built $image; image ID and archived image hash are recorded under evidence/images/."
