#!/usr/bin/env python3
"""Compare deterministic baseline fingerprints from PostgreSQL and MySQL."""

import argparse
import json
from pathlib import Path
import sys


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--postgres", default="evidence/seed/postgres.json")
    ap.add_argument("--mysql", default="evidence/seed/mysql.json")
    ap.add_argument("--out", default="evidence/seed/fingerprint-comparison.json")
    args = ap.parse_args()
    root = Path(__file__).resolve().parents[1]
    docs = {}
    failures = []
    for engine, path in (("postgres", args.postgres), ("mysql", args.mysql)):
        p = Path(path)
        if not p.is_absolute(): p = root / p
        try:
            docs[engine] = json.loads(p.read_text())
        except Exception as exc:
            failures.append(f"{engine}: cannot read {p}: {exc}")
    if len(docs) == 2:
        for field in ("seed", "generator_version", "customers", "products", "orders", "order_items", "inventory_quantity_each"):
            a = docs["postgres"].get("dataset", {}).get(field)
            b = docs["mysql"].get("dataset", {}).get(field)
            if a != b: failures.append(f"dataset.{field} differs: postgres={a!r}, mysql={b!r}")
        tables_a = docs["postgres"].get("tables", {})
        tables_b = docs["mysql"].get("tables", {})
        if set(tables_a) != set(tables_b): failures.append("table sets differ")
        for table in sorted(set(tables_a) & set(tables_b)):
            a, b = tables_a[table], tables_b[table]
            if a.get("count") != b.get("count"): failures.append(f"{table}: row counts differ")
            if a.get("sha256") != b.get("sha256"): failures.append(f"{table}: canonical data SHA-256 differs")
    report = {"passed": not failures, "engines": list(docs), "table_count": len(docs.get("postgres", {}).get("tables", {})), "failures": failures}
    out = Path(args.out)
    if not out.is_absolute(): out = root / out
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps(report, indent=2))
    return 0 if not failures else 1


if __name__ == "__main__":
    raise SystemExit(main())

