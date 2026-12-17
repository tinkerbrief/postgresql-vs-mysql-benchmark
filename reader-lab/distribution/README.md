# ART-015 distribution and verification

Canonical editorial article: [PostgreSQL vs MySQL: Differences, Benchmarks, and When to Use Each](https://tinkerbrief.com/postgresql-vs-mysql/).

The original reader lab files are preserved without modifications so `SHA256SUMS` still verifies the original evidence. Additional distribution and review files do not change the recorded benchmark or make it a new measurement.

## Obtain the original data

The original article provides the source ZIP and 15 raw-event companion ZIP parts. To restore the recorded 90 gzip CSV event files from the original host:

```sh
python3 distribution/fetch_events.py
sha256sum -c SHA256SUMS
sha256sum -c SHA256SUMS.events
```

Alternatively, download the 15 ZIP parts independently and run `python3 distribution/fetch_events.py --parts-dir /path/to/parts`. The fetcher verifies each ZIP SHA-256 and every extracted event hash before installing the event files. It refuses unknown, duplicate or unsafe archive paths and refuses to overwrite a different existing file. Python 3.11 or later is required.

The public mirror is [GitHub Release v1.0.0](https://github.com/tinkerbrief/postgresql-vs-mysql-benchmark/releases/tag/v1.0.0). All 15 event ZIP parts and the reader lab ZIP have matching SHA-256 digests. To retrieve the same original event archives from GitHub instead of the website:

```sh
python3 distribution/fetch_events.py --base-url https://github.com/tinkerbrief/postgresql-vs-mysql-benchmark/releases/download/v1.0.0/
sha256sum -c SHA256SUMS.events
```

No Git LFS or paid storage is used.

Follow the original [README](../README.md) for evidence verification and isolated lab reproduction. The original README describes the companion archive generically; the actual published download is split into 15 ZIP parts. This is the same experiment, not two independent benchmark studies.

## Published article and repository

The [article](https://tinkerbrief.com/postgresql-vs-mysql/) links to the public repository and release alongside the original downloads. Use the [result-to-source map](RESULT-SOURCES.md) and [run source index](run-source-index.csv) to trace each reported result to its raw event archive.
