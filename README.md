# PostgreSQL vs MySQL — TinkerBrief ART-015 benchmark

Reproducible source code, measured results and traceable evidence for [PostgreSQL vs MySQL: Differences, Benchmarks, and When to Use Each](https://tinkerbrief.com/postgresql-vs-mysql/).

This is the same recorded experiment as the article, not an independent second study. The original lab uses PostgreSQL 19.0 and MySQL 9.7.4.1, a Go harness, synthetic data, and a shared four-vCPU VM. Results are specific to its environment, configurations and workloads.

## Start here

| What you want | File |
|---|---|
| Find the exact runs behind each article result | [Result-to-source map](reader-lab/distribution/RESULT-SOURCES.md) |
| Browse all 90 runs and find their precise raw ZIP part, SHA-256, config, metrics and logs | [Run source index CSV](reader-lab/distribution/run-source-index.csv) |
| Compare median throughput, p95 and ranges | [Cell results CSV](reader-lab/results/cells.csv) |
| Inspect individual run results | [Run results CSV](reader-lab/results/results.csv) |
| Inspect CPU, memory and I/O | [Resource results CSV](reader-lab/results/resources.csv) |
| Recompute article tables from raw data | [Verified tables](reader-lab/review/qa-2026-12-17/article-tables.md) and [analysis scripts](reader-lab/analysis/) |
| Examine experiment versions, parity, exclusions and setup | [Run manifest](reader-lab/run-manifest.json), [original methodology](reader-lab/README.md) |
| Get the raw data | [Download and verify all 15 event archives](reader-lab/distribution/README.md) |
| Audit the release | [QA report](reader-lab/review/qa-2026-12-17/QA.md) |

## Verify the original recorded data

```sh
cd reader-lab
sha256sum -c SHA256SUMS
python3 distribution/fetch_events.py
sha256sum -c SHA256SUMS.events
python3 scripts/recompute.py
python3 scripts/validate_matrix.py
python3 analysis/aggregate.py
python3 analysis/check_cells.py
python3 analysis/resources.py
```

Run in a disposable working copy if you want to preserve the recorded CSVs. This requires Python 3.11+, Linux SHA-256 utilities and sufficient disk space. The original 72-run full matrix, 16 smoke runs and two capacity runs were independently reconciled. All 30 published table rows matched. See [QA details](reader-lab/review/qa-2026-12-17/QA.md).

The original benchmark used Go 1.27.1. For a new run use a current supported patched toolchain; Go 1.27.5 passed compilation, unit tests, vet and source vulnerability scanning during this review. Changing toolchains can change performance, so label new runs separately. Use only an authorized isolated lab as specified in the original README. No fresh database run was performed during this release review.

## Dataset downloads

The website is the original source. [GitHub Release v1.0.0](https://github.com/tinkerbrief/postgresql-vs-mysql-benchmark/releases/tag/v1.0.0) mirrors the 15 event ZIP parts and original reader lab ZIP byte-for-byte, with release checksums for verification. Raw files are not committed to the Git tree to avoid permanently inflating clones.

## Licensing

Original TinkerBrief code: [MIT](LICENSE). Original synthetic data, measured results and evidence: [CC BY 4.0](DATA-LICENSE.md). Third-party dependencies retain their licenses; see [dependency inventory](reader-lab/distribution/DEPENDENCIES.md). Cite the canonical article and source run IDs when reusing results.

Public release: [v1.0.0](https://github.com/tinkerbrief/postgresql-vs-mysql-benchmark/releases/tag/v1.0.0).
