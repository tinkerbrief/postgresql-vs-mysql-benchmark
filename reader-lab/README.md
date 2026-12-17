# ART-015 reader lab

This is a synthetic PostgreSQL 19.0 and MySQL 9.7.4.1 comparison. It uses a Go client and runs one database at a time. Results describe the recorded shared VM and are not a production performance guarantee. MySQL uses a locally built wrapper around Oracle's signed Debian packages; it is not the official MySQL Docker image.

## Contents

- `schema/`: matching DDL; the Go harness is the source of truth.
- `harness/`: pinned Go modules, deterministic generator and workloads.
- `mysql/`, `compose.yaml`, `scripts/`: pinned build, setup, runner and checks.
- `results/full/`, `results/smoke-03/` and `results/capacity-02/`: summaries, configurations and sampled metrics. Raw events are in the companion events archive. Earlier attempts and their reasons are described in the manifest.
- `results/results.csv`, `cells.csv`, `resources.csv`: reconciled run, aggregate and sampled resource tables.
- `analysis/`: aggregation, checks and figure rendering; `evidence/`: selected configuration, seed and plan evidence.
- `SHA256SUMS`: checksums for extracted files.

## Check the supplied results

Extract both archives into the same parent directory. The events archive adds files to the existing `ART-015-reader-lab/` directory. From that directory on Linux:

```sh
sha256sum -c SHA256SUMS
sha256sum -c SHA256SUMS.events
python3 scripts/recompute.py
python3 scripts/validate_matrix.py
python3 analysis/aggregate.py
python3 analysis/check_cells.py
python3 analysis/resources.py
# Optional: install Pillow 13 in a virtual environment, then:
python3 analysis/render.py --out figures
```

Recomputation may take time and memory. The fixed measurement window counts successful completions within the window; late completions and failures remain in the raw events. Percentiles use nearest rank. Cell values are medians of three run values; ranges show min/max. Resource deltas use the first and last in-window samples. A cgroup path is redacted in the reader copy.

## Reproduce on a fresh authorized isolated Linux lab

Preserve the extracted evidence. Create a separate working directory containing only the source and manifest:

```sh
mkdir art015-work
cp -R .env.lab.example compose.yaml seed-definition.json schema harness mysql scripts analysis run-manifest.json art015-work/
cd art015-work
```

This preset needs Linux/amd64, at least four available CPUs numbered 0–3, Docker Engine and Compose, Go 1.27.1, Python 3, taskset, gzip and sufficient disk. The scripts require at least 3 GiB available before each database start, 1 GiB after start and 20 GiB disk free. Database affinity is CPUs 0–1 and client affinity is CPUs 2–3. The operating system and other workloads may schedule on all CPUs. Check local capacity, existing resources and port availability first. Use a fresh workspace with no existing ART-015 containers or volumes. Setup creates dedicated Docker resources and a MySQL image archive; do not run on production or shared customer systems.

```sh
umask 077
python3 scripts/prepare-reader-host.py --confirm-isolated-lab
mkdir -p bin
(cd harness && env GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0 \
  go build -trimpath -buildvcs=false -o ../bin/art015-dbbench .)
sha256sum bin/art015-dbbench > bin/art015-dbbench.sha256
cp .env.lab.example .env.lab
chmod 600 .env.lab
```

Edit `.env.lab` locally: generate three distinct random hexadecimal secrets, set both DSNs to match them, and never share the file. Build the pinned MySQL package wrapper, then set `MYSQL_IMAGE_ID` to the contents of `evidence/images/mysql-debian13-r2-image-id.txt`. The new image ID can differ from the recorded one because Debian dependencies and build metadata may change. The Dockerfile pins the base digest, MySQL package version and signing fingerprint. Inspect the package inventory and record any differences.

```sh
scripts/build-mysql-image.sh
# Set MYSQL_IMAGE_ID in .env.lab now.
set -a
. ./.env.lab
set +a
docker pull "$PG_IMAGE"
scripts/setup-postgres.sh
scripts/setup-mysql.sh
scripts/client-capacity.sh
ART015_RUN_LABEL=smoke-03 scripts/run-matrix.sh smoke
```

Review `results/smoke-03/matrix_validation.json`, recomputation, plans, resource samples and error counts. Full measurement requires a passing smoke gate and a frozen matrix in the manifest. Preserve the supplied manifest and record the new host, image ID, dataset fingerprints, smoke result and exact plan in a fresh manifest before setting `matrix_frozen=true`, `smoke_gate="passed"` and `matrix.cells=72`. Then run `scripts/run-matrix.sh full`. The full schedule is 72 runs with 20 seconds warmup and 60 seconds measurement each, plus setup and checks. Existing result folders are protected from overwrite.

The scripts stop only the ART-015 containers. Named volumes and images remain for inspection; remove them manually only after verifying ownership and deciding they are no longer needed. The lab does not test failover, managed service costs or production traffic.
