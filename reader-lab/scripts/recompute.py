#!/usr/bin/env python3
"""Independently recompute run summaries from the gzip per-operation CSVs."""

from __future__ import annotations

import argparse
import csv
import gzip
import hashlib
import json
import math
import sys
from pathlib import Path


def nearest_rank(values: list[int], p: float) -> float:
    if not values:
        return 0.0
    ordered = sorted(values)
    index = max(0, min(len(ordered) - 1, math.ceil(p * len(ordered)) - 1))
    return ordered[index] / 1_000_000


def close(a: float, b: float, tolerance: float = 1e-6) -> bool:
    return math.isfinite(a) and math.isfinite(b) and abs(a - b) <= tolerance


def recompute(summary_path: Path, package_root: Path) -> tuple[list[dict], list[str], dict]:
    problems: list[str] = []
    try:
        summary = json.loads(summary_path.read_text())
    except Exception as exc:  # report all malformed evidence
        return [], [f"{summary_path}: invalid JSON: {exc}"], {}

    archive = Path(summary.get("raw_events_gzip", ""))
    if not archive.is_absolute():
        archive = package_root / archive
    if not archive.is_file():
        return [], [f"{summary_path}: raw event archive missing: {archive}"], summary

    digest = hashlib.sha256(archive.read_bytes()).hexdigest()
    stats: dict[str, dict] = {}
    events = 0
    try:
        with gzip.open(archive, "rt", newline="") as stream:
            reader = csv.DictReader(stream)
            expected_headers = {
                "class", "worker", "sequence", "start_offset_ns", "end_offset_ns",
                "latency_ns", "outcome", "error_class", "error",
            }
            if not reader.fieldnames or not expected_headers.issubset(reader.fieldnames):
                return [], [f"{archive}: missing raw event columns"], summary
            for row in reader:
                events += 1
                cls = row["class"]
                item = stats.setdefault(cls, {"outcomes": {}, "latencies": [], "timeouts": 0})
                outcome = row["outcome"]
                item["outcomes"][outcome] = item["outcomes"].get(outcome, 0) + 1
                try:
                    start_ns = int(row["start_offset_ns"])
                    end_ns = int(row["end_offset_ns"])
                    latency_ns = int(row["latency_ns"])
                except (TypeError, ValueError):
                    problems.append(f"{archive}: non-integer event timing at event {events}")
                    continue
                if start_ns < 0 or end_ns < start_ns or latency_ns < 0:
                    problems.append(f"{archive}: invalid monotonic timing at event {events}")
                if abs((end_ns - start_ns) - latency_ns) > 1_000_000:
                    problems.append(f"{archive}: latency and offsets differ by >1ms at event {events}")
                if outcome == "success":
                    item["latencies"].append(latency_ns)
                if row["error_class"] == "context_timeout_or_cancel":
                    item["timeouts"] += 1
    except Exception as exc:
        return [], [f"{archive}: cannot read event archive: {exc}"], summary

    duration = float(summary.get("actual_measurement_window_seconds", 0))
    if duration <= 0 or not math.isfinite(duration):
        problems.append(f"{summary_path}: invalid measurement window {duration!r}")

    recorded = summary.get("classes", {})
    if set(stats) != set(recorded):
        problems.append(f"{summary_path}: raw classes {sorted(stats)} differ from summary {sorted(recorded)}")

    rows: list[dict] = []
    recomputed_total = {"started": 0, "successful_in_window": 0, "late_success": 0,
                        "failed": 0, "late_failed": 0, "timed_out_or_canceled": 0,
                        "latency_samples": 0}
    for cls in sorted(set(stats) | set(recorded)):
        raw = stats.get(cls, {"outcomes": {}, "latencies": [], "timeouts": 0})
        counts = {
            "started": sum(raw["outcomes"].values()),
            "successful_in_window": raw["outcomes"].get("success", 0),
            "late_success": raw["outcomes"].get("late_success", 0),
            "failed": raw["outcomes"].get("failed", 0),
            "late_failed": raw["outcomes"].get("late_failed", 0),
            "timed_out_or_canceled": raw["timeouts"],
            "latency_samples": len(raw["latencies"]),
        }
        unknown = set(raw["outcomes"]) - {"success", "late_success", "failed", "late_failed"}
        if unknown:
            problems.append(f"{summary_path}: unknown outcomes for {cls}: {sorted(unknown)}")

        doc = recorded.get(cls, {})
        saved = doc.get("counts", {})
        for name, value in counts.items():
            if saved.get(name) != value:
                problems.append(f"{summary_path}: {cls}.{name}: raw={value} summary={saved.get(name)!r}")
        latency = {
            "p50_ms": nearest_rank(raw["latencies"], 0.50),
            "p95_ms": nearest_rank(raw["latencies"], 0.95),
            "p99_ms": nearest_rank(raw["latencies"], 0.99),
            "min_ms": min(raw["latencies"], default=0) / 1_000_000,
            "max_ms": max(raw["latencies"], default=0) / 1_000_000,
        }
        saved_latency = doc.get("successful_in_window_latency_ms", {})
        for name, value in latency.items():
            if not close(float(saved_latency.get(name, math.nan)), value):
                problems.append(f"{summary_path}: {cls}.{name}: raw={value} summary={saved_latency.get(name)!r}")
        throughput = counts["successful_in_window"] / duration if duration > 0 else 0
        saved_throughput = float(doc.get("successful_ops_per_sec", math.nan))
        if not close(saved_throughput, throughput, 1e-9):
            problems.append(f"{summary_path}: {cls}.throughput: raw={throughput} summary={saved_throughput!r}")
        row = {
            "summary_file": str(summary_path.relative_to(package_root)),
            "engine": summary.get("engine"), "server_version": summary.get("server_version"),
            "run_id": summary.get("run_id"), "repetition": summary.get("repetition"),
            "workload": summary.get("workload"), "concurrency": summary.get("concurrency"),
            "seed": summary.get("seed"), "class": cls,
            "duration_seconds": duration, "raw_events": counts["started"],
            **counts, **latency, "successful_ops_per_sec": throughput,
            "events_sha256": digest,
        }
        rows.append(row)
        for key in recomputed_total:
            recomputed_total[key] += counts[key]

    total_doc = summary.get("total", {})
    total_counts = total_doc.get("counts", {})
    for key, value in recomputed_total.items():
        if total_counts.get(key) != value:
            problems.append(f"{summary_path}: total.{key}: raw={value} summary={total_counts.get(key)!r}")
    if total_counts.get("latency_samples") != len([value for cls in stats.values() for value in cls["latencies"]]):
        problems.append(f"{summary_path}: total latency sample count does not match raw events")
    total_latencies = [value for cls in stats.values() for value in cls["latencies"]]
    total_latency = {
        "p50_ms": nearest_rank(total_latencies, .50),
        "p95_ms": nearest_rank(total_latencies, .95),
        "p99_ms": nearest_rank(total_latencies, .99),
        "min_ms": min(total_latencies, default=0) / 1_000_000,
        "max_ms": max(total_latencies, default=0) / 1_000_000,
    }
    saved_total_latency = total_doc.get("successful_in_window_latency_ms", {})
    for name, value in total_latency.items():
        if not close(float(saved_total_latency.get(name, math.nan)), value):
            problems.append(f"{summary_path}: total.{name}: raw={value} summary={saved_total_latency.get(name)!r}")
    throughput = recomputed_total["successful_in_window"] / duration if duration > 0 else 0
    if not close(float(total_doc.get("successful_ops_per_sec", math.nan)), throughput, 1e-9):
        problems.append(f"{summary_path}: total throughput mismatch")

    expected_writes = 0
    for row in rows:
        if row["class"] == "durable_order_transaction":
            expected_writes = row["successful_in_window"] + row["late_success"]
    integrity = summary.get("write_integrity", {})
    if integrity.get("expected_committed_orders") != expected_writes:
        problems.append(f"{summary_path}: write integrity expected count disagrees with raw events")
    if integrity.get("passed") is not True:
        problems.append(f"{summary_path}: write integrity check failed")

    return rows, problems, {"summary": summary, "events_sha256": digest, "raw_event_count": events}


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--input", default="results/full/raw", help="directory containing *_summary.json and raw events")
    parser.add_argument("--out", default="results/full/recomputed.csv")
    parser.add_argument("--report", default="results/full/recomputation.json")
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    input_dir = Path(args.input)
    if not input_dir.is_absolute(): input_dir = root / input_dir
    summaries = sorted(input_dir.glob("*_summary.json"))
    if not summaries:
        print(f"no run summaries found in {input_dir}", file=sys.stderr)
        return 2

    all_rows: list[dict] = []
    failures: list[str] = []
    run_reports = []
    for path in summaries:
        rows, problems, report = recompute(path, root)
        all_rows.extend(rows)
        failures.extend(problems)
        run_reports.append({"file": str(path.relative_to(root)), "raw_event_count": report.get("raw_event_count"),
                           "events_sha256": report.get("events_sha256"), "passed": not problems,
                           "problems": problems})

    columns = ["summary_file", "engine", "server_version", "run_id", "repetition", "workload", "concurrency", "seed", "class", "duration_seconds", "raw_events", "started", "successful_in_window", "late_success", "failed", "late_failed", "timed_out_or_canceled", "latency_samples", "p50_ms", "p95_ms", "p99_ms", "min_ms", "max_ms", "successful_ops_per_sec", "events_sha256"]
    out_path = Path(args.out)
    if not out_path.is_absolute(): out_path = root / out_path
    out_path.parent.mkdir(parents=True, exist_ok=True)
    with out_path.open("w", newline="") as stream:
        writer = csv.DictWriter(stream, fieldnames=columns)
        writer.writeheader()
        writer.writerows(all_rows)
    report_path = Path(args.report)
    if not report_path.is_absolute(): report_path = root / report_path
    report_path.parent.mkdir(parents=True, exist_ok=True)
    report = {"passed": not failures, "summaries": len(summaries), "recomputed_class_rows": len(all_rows),
              "failures": failures, "runs": run_reports, "csv": str(out_path.relative_to(root))}
    report_path.write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps({"passed": report["passed"], "summaries": len(summaries), "rows": len(all_rows), "failures": failures[:10]}, indent=2))
    return 0 if not failures else 1


if __name__ == "__main__":
    raise SystemExit(main())

