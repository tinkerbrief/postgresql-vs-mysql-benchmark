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

The planned independent mirror is the dedicated TinkerBrief organization repository `postgresql-vs-mysql-benchmark`. GitHub Releases are the proposed destination for identical event ZIP parts if the owner approves the public mirror. The release URL is not yet live; use the original source until it is verified. After publication, pass the verified release asset base URL to `--base-url` to retrieve the same hashes from the mirror. No Git LFS or paid storage is assumed.

Follow the original [README](../README.md) for evidence verification and isolated lab reproduction. The original README describes the companion archive generically; the actual published download is split into 15 ZIP parts. This is the same experiment, not two independent benchmark studies.

## Proposed article copy (after public mirror verification)

> Download the original benchmark package and raw event archives directly from TinkerBrief, or browse the same benchmark source, methodology, results and mirrored evidence on the TinkerBrief Benchmark Lab on GitHub.

Keep existing downloads and canonical URL intact. Add the GitHub link only after its final public path and release assets are verified, and repeat saved-editor Yoast and public rendering QA.
