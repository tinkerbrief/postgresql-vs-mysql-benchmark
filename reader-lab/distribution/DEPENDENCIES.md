# Dependency license inventory

Module versions are pinned in `harness/go.mod` and `harness/go.sum`. The Go 1.27.1 archive was validated against its official release index; all module hashes verified after download. License files were inspected in the downloaded module cache. This is an inventory, not a legal opinion or a grant of rights to the ART-015 material.

| Module | License observed in downloaded source |
|---|---|
| github.com/go-sql-driver/mysql v1.10.2 | MPL-2.0 |
| github.com/jackc/pgx/v5 v5.13.0 | MIT |
| github.com/jackc/puddle/v2 v2.2.3 | MIT |
| github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 | MIT |
| github.com/jackc/pgpassfile v1.0.0 | MIT |
| filippo.io/edwards25519 v1.2.0 | BSD-3-Clause |
| golang.org/x/text v0.41.0 | BSD-3-Clause |
| golang.org/x/sync v0.22.0 | BSD-3-Clause |

Release scope: original TinkerBrief source, reproducibility instructions, compact results, synthetic events and metadata only. Do not include downloaded module source, compiled Go binary, Docker images, database binaries, Debian packages, credentials or Go toolchain. Downstream builders fetch dependencies from their respective upstreams under their own terms. The MySQL wrapper recipe references Oracle's package repository; the actual packages are not redistributed. PostgreSQL and base image dependencies remain separately licensed.

Owner approved MIT for original code and CC BY 4.0 for original synthetic data and results on 17 December 2026. Third-party rights remain unchanged. No third-party source, binaries, database images or packages are included.
