#!/usr/bin/env python3
"""Sample host and benchmark-process resource counters once per second on Linux."""

from __future__ import annotations

import argparse
import json
import os
import signal
import time
from datetime import datetime, timezone
from pathlib import Path


def read_cpu():
    fields = Path("/proc/stat").read_text().splitlines()[0].split()[1:]
    values = [int(x) for x in fields]
    idle = values[3] + (values[4] if len(values) > 4 else 0)
    return sum(values), idle


def memory():
    result = {}
    for line in Path("/proc/meminfo").read_text().splitlines():
        key, _, rest = line.partition(":")
        if key in {"MemTotal", "MemAvailable"}:
            result[key.lower() + "_bytes"] = int(rest.strip().split()[0]) * 1024
    return result


def disk_io():
    reads = writes = 0
    for line in Path("/proc/diskstats").read_text().splitlines():
        fields = line.split()
        if len(fields) >= 10:
            # Linux sector counters use 512-byte sectors.
            reads += int(fields[5]) * 512
            writes += int(fields[9]) * 512
    return reads, writes


def process(pid: int):
    base = Path(f"/proc/{pid}")
    try:
        raw = (base / "stat").read_text()
        tail = raw[raw.rfind(")") + 2 :].split()
        ticks = int(tail[11]) + int(tail[12])
        rss_pages = int(tail[21])
        page_size = os.sysconf("SC_PAGE_SIZE")
        status = (base / "status").read_text().splitlines()
        hwm = next((int(x.split()[1]) * 1024 for x in status if x.startswith("VmHWM:")), None)
        return {"process_cpu_seconds": ticks / os.sysconf("SC_CLK_TCK"),
                "process_rss_bytes": rss_pages * page_size,
                "process_peak_rss_bytes": hwm}
    except (FileNotFoundError, PermissionError, IndexError, ValueError):
        return {"process_cpu_seconds": None, "process_rss_bytes": None, "process_peak_rss_bytes": None}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--pid", type=int, required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--duration", type=int, default=80)
    ap.add_argument("--min-mem-available-bytes", type=int, default=0)
    args = ap.parse_args()
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    previous = read_cpu()
    started = time.monotonic()
    end = started + args.duration
    stopping = False
    safety_stop_triggered = False
    def request_stop(_signum, _frame):
        nonlocal stopping
        stopping = True
    signal.signal(signal.SIGTERM, request_stop)
    signal.signal(signal.SIGINT, request_stop)
    with out.open("w") as stream:
        while not stopping and time.monotonic() < end:
            now = time.monotonic()
            current = read_cpu()
            total_delta = current[0] - previous[0]
            idle_delta = current[1] - previous[1]
            host_cpu = (100 * (total_delta - idle_delta) / total_delta) if total_delta > 0 else None
            previous = current
            reads, writes = disk_io()
            mem = memory()
            mem_available = mem.get("memavailable_bytes")
            if (not safety_stop_triggered and args.min_mem_available_bytes > 0
                    and mem_available is not None and mem_available < args.min_mem_available_bytes):
                safety_stop_triggered = True
                try:
                    os.kill(args.pid, signal.SIGTERM)
                except (ProcessLookupError, PermissionError):
                    pass
            row = {
                "timestamp_utc": datetime.now(timezone.utc).isoformat(),
                "elapsed_seconds": now - started,
                "host_cpu_percent": host_cpu,
                **mem,
                "disk_read_bytes_cumulative": reads,
                "disk_write_bytes_cumulative": writes,
                **process(args.pid),
                "minimum_mem_available_bytes": args.min_mem_available_bytes,
                "safety_stop_triggered": safety_stop_triggered,
            }
            stream.write(json.dumps(row, separators=(",", ":")) + "\n")
            stream.flush()
            time.sleep(min(1.0, max(0.0, end - time.monotonic())))


if __name__ == "__main__":
    main()

