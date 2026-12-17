#!/usr/bin/env python3
"""Record host headroom and refuse to start a database outside the budget."""

from __future__ import annotations

import argparse
import json
import os
from datetime import datetime, timezone
from pathlib import Path
import shutil


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--path", required=True, help="filesystem whose free space will be checked")
    ap.add_argument("--out", required=True)
    ap.add_argument("--stage", required=True)
    ap.add_argument("--min-mem-bytes", type=int, required=True)
    ap.add_argument("--min-disk-bytes", type=int, default=20 * 1024**3)
    args = ap.parse_args()

    mem_available = None
    for line in Path("/proc/meminfo").read_text().splitlines():
        if line.startswith("MemAvailable:"):
            mem_available = int(line.split()[1]) * 1024
            break
    if mem_available is None:
        raise SystemExit("MemAvailable is unavailable; refusing resource gate")

    disk_free = shutil.disk_usage(args.path).free
    load = list(os.getloadavg())
    report = {
        "captured_at_utc": datetime.now(timezone.utc).isoformat(),
        "stage": args.stage,
        "mem_available_bytes": mem_available,
        "minimum_mem_available_bytes": args.min_mem_bytes,
        "disk_free_bytes": disk_free,
        "minimum_disk_free_bytes": args.min_disk_bytes,
        "load_average_1_5_15": load,
        "passed": mem_available >= args.min_mem_bytes and disk_free >= args.min_disk_bytes,
    }
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps(report))
    return 0 if report["passed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
