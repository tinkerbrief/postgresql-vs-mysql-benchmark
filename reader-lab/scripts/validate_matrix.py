#!/usr/bin/env python3
"""Validate exact ART-015 matrix coverage and paired run inputs."""

from __future__ import annotations

import argparse
import json
import math
import sys
from pathlib import Path


def load(path: Path, problems: list[str]):
    try:
        return json.loads(path.read_text())
    except Exception as exc:
        problems.append(f"{path}: invalid JSON: {exc}")
        return None


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--input", default="results/full/raw")
    parser.add_argument("--out", default="results/full/matrix_validation.json")
    parser.add_argument("--reps", type=int, default=3)
    parser.add_argument("--concurrency", default="1,8,32")
    parser.add_argument("--workloads", default="point,join,order,mixed")
    parser.add_argument("--expected-cells", type=int, default=72)
    parser.add_argument("--recomputation", default="results/full/recomputation.json")
    parser.add_argument("--require-zero-errors", action="store_true", help="fail if any measured operation failed; use for smoke")
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    input_dir = Path(args.input)
    if not input_dir.is_absolute(): input_dir = root / input_dir
    expected_concurrency = {int(x) for x in args.concurrency.split(",") if x}
    expected_workloads = {x for x in args.workloads.split(",") if x}
    expected = {(rep, engine, workload, concurrency)
                for rep in range(1, args.reps + 1)
                for engine in ("postgres", "mysql")
                for workload in expected_workloads
                for concurrency in expected_concurrency}
    problems: list[str] = []
    summaries = []
    paths = sorted(input_dir.glob("*_summary.json"))
    if not paths:
        problems.append(f"no *_summary.json files found in {input_dir}")

    keys: dict[tuple, list[str]] = {}
    run_ids: dict[int, str] = {}
    versions: dict[str, set[str]] = {"postgres": set(), "mysql": set()}
    cell_docs: dict[tuple, dict] = {}
    warning_cells: list[dict] = []
    config_errors: list[str] = []
    for path in paths:
        summary = load(path, problems)
        if not isinstance(summary, dict): continue
        try:
            key = (int(summary["repetition"]), summary["engine"], summary["workload"], int(summary["concurrency"]))
        except Exception as exc:
            problems.append(f"{path}: incomplete matrix coordinates: {exc}")
            continue
        keys.setdefault(key, []).append(path.name)
        cell_docs[key] = summary
        if key not in expected:
            problems.append(f"{path.name}: unexpected cell {key}")
        if summary.get("status") not in {"completed", "completed_with_errors"}:
            problems.append(f"{path.name}: status={summary.get('status')!r}")
        if summary.get("interrupted") is not False:
            problems.append(f"{path.name}: interrupted={summary.get('interrupted')!r}")
        if summary.get("shutdown_bounded") is not True:
            problems.append(f"{path.name}: shutdown was not bounded")
        if summary.get("actual_measurement_window_seconds", 0) != summary.get("configured_measurement_seconds"):
            problems.append(f"{path.name}: configured and actual measurement windows differ")
        if not math.isfinite(float(summary.get("actual_measurement_window_seconds", math.nan))):
            problems.append(f"{path.name}: non-finite measurement duration")

        run_id = summary.get("run_id")
        if run_id in run_ids:
            problems.append(f"{path.name}: run_id {run_id} duplicates {run_ids[run_id]}")
        else:
            run_ids[run_id] = path.name
        versions.setdefault(summary.get("engine"), set()).add(summary.get("server_version"))
        raw = Path(summary.get("raw_events_gzip", ""))
        if not raw.is_absolute(): raw = root / raw
        if not raw.is_file() or raw.stat().st_size == 0:
            problems.append(f"{path.name}: missing/empty raw event artifact {raw}")

        config = path.with_name(path.name.replace("_summary.json", "_config.json"))
        config_doc = load(config, problems) if config.is_file() else None
        if not isinstance(config_doc, dict):
            problems.append(f"{path.name}: missing engine configuration transcript {config.name}")
        else:
            if config_doc.get("engine") != summary.get("engine"):
                config_errors.append(f"{path.name}: engine snapshot mismatch")
            if config_doc.get("server_version") != summary.get("server_version"):
                config_errors.append(f"{path.name}: engine version snapshot mismatch")
            if config_doc.get("database") != "art015_lab":
                config_errors.append(f"{path.name}: unexpected database name")
            if config_doc.get("isolation", config_doc.get("session_isolation")) is None:
                config_errors.append(f"{path.name}: missing session isolation")

        total = summary.get("total", {}).get("counts", {})
        started = total.get("started")
        accounted = sum(total.get(k, 0) for k in ("successful_in_window", "late_success", "failed", "late_failed"))
        if started != accounted:
            problems.append(f"{path.name}: started operations {started} != outcomes {accounted}")
        if total.get("latency_samples") != total.get("successful_in_window"):
            problems.append(f"{path.name}: latency sample count does not match in-window successes")

        write_class = summary.get("classes", {}).get("durable_order_transaction", {}).get("counts", {})
        expected_orders = write_class.get("successful_in_window", 0) + write_class.get("late_success", 0)
        integrity = summary.get("write_integrity", {})
        if integrity.get("expected_committed_orders") != expected_orders:
            problems.append(f"{path.name}: write-integrity expected order count disagrees")
        if integrity.get("passed") is not True:
            problems.append(f"{path.name}: write-integrity reconciliation failed")
        error_count = total.get("failed", 0) + total.get("late_failed", 0)
        if error_count:
            warning_cells.append({"file": path.name, "errors": error_count,
                                  "timed_out_or_canceled": total.get("timed_out_or_canceled", 0),
                                  "note": "Visible in raw events; classify before editorial interpretation."})
            if args.require_zero_errors:
                problems.append(f"{path.name}: smoke cell has {error_count} failed operations")
        summaries.append({"file": path.name, "key": list(key), "status": summary.get("status"),
                          "errors": error_count, "run_id": run_id})

    duplicated = {str(k): v for k, v in keys.items() if len(v) != 1}
    if duplicated: problems.append(f"duplicate matrix coordinates: {duplicated}")
    missing = sorted(expected - set(keys))
    extra = sorted(set(keys) - expected)
    if missing: problems.append(f"missing cells: {missing}")
    if extra: problems.append(f"unexpected coordinates: {extra}")
    if len(paths) != args.expected_cells:
        problems.append(f"found {len(paths)} summary files; expected {args.expected_cells}")
    for engine, observed in versions.items():
        if len(observed) != 1 or None in observed:
            problems.append(f"{engine} server version was not constant across cells: {sorted(str(x) for x in observed)}")
    problems.extend(config_errors)

    # Exact paired inputs are required for each repetition/workload/concurrency.
    for rep in range(1, args.reps + 1):
        for workload in expected_workloads:
            for concurrency in expected_concurrency:
                pg = cell_docs.get((rep, "postgres", workload, concurrency))
                my = cell_docs.get((rep, "mysql", workload, concurrency))
                if not pg or not my: continue
                for field in ("seed", "warmup_seconds", "configured_measurement_seconds"):
                    if pg.get(field) != my.get(field):
                        problems.append(f"paired input mismatch rep={rep} {workload} c={concurrency}: {field}")

    recomputation = Path(args.recomputation)
    if not recomputation.is_absolute(): recomputation = root / recomputation
    rec = load(recomputation, problems) if recomputation.is_file() else None
    if not isinstance(rec, dict) or rec.get("passed") is not True:
        problems.append("independent raw-event recomputation has not passed")

    report = {
        "passed": not problems,
        "matrix": {"expected_cells": args.expected_cells, "observed_summary_files": len(paths),
                   "repetitions": args.reps, "engines": ["postgres", "mysql"],
                   "workloads": sorted(expected_workloads), "concurrency": sorted(expected_concurrency)},
        "engine_versions": {k: sorted(str(v) for v in values) for k, values in versions.items()},
        "completed_cells": summaries,
        "cells_with_errors": warning_cells,
        "problems": problems,
        "note": "A passing structural matrix report does not remove or excuse counted operation errors; classify them separately.",
    }
    out_path = Path(args.out)
    if not out_path.is_absolute(): out_path = root / out_path
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps({"passed": report["passed"], "cells": len(paths), "errors_in_cells": len(warning_cells), "problems": problems[:12]}, indent=2))
    return 0 if not problems else 1


if __name__ == "__main__":
    raise SystemExit(main())

