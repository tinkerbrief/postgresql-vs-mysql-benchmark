#!/usr/bin/env python3
"""Aggregate independently reconciled run metrics; retain the replicate range."""
import argparse, csv, json, statistics
from pathlib import Path

def main():
    p=argparse.ArgumentParser()
    p.add_argument('--recomputed',default='results/full/recomputed.csv')
    p.add_argument('--raw',default='results/full/raw')
    p.add_argument('--out',default='results/cells.csv')
    p.add_argument('--runs',default='results/results.csv')
    a=p.parse_args()
    raw=Path(a.raw); rows=[]
    for path in sorted(raw.glob('*_summary.json')):
        s=json.loads(path.read_text()); t=s['total']; c=t['counts']; l=t['successful_in_window_latency_ms']
        rows.append(dict(engine=s['engine'],workload=s['workload'],concurrency=s['concurrency'],
            repetition=s['repetition'],run_id=s['run_id'],**{'class':'total'},duration_seconds=s['actual_measurement_window_seconds'],
            started=c['started'],successful_in_window=c['successful_in_window'],late_success=c['late_success'],
            failed=c['failed'],late_failed=c['late_failed'],timed_out_or_canceled=c['timed_out_or_canceled'],
            successful_ops_per_sec=t['successful_ops_per_sec'],p50_ms=l['p50_ms'],p95_ms=l['p95_ms'],p99_ms=l['p99_ms']))
    with open(a.recomputed,newline='') as f:
        for r in csv.DictReader(f):
            rows.append({k:r[k] for k in rows[0]})
    if not rows: raise SystemExit('no runs')
    fields=list(rows[0])
    out=Path(a.runs); out.parent.mkdir(parents=True,exist_ok=True)
    with out.open('w',newline='') as f:
        w=csv.DictWriter(f,fieldnames=fields); w.writeheader(); w.writerows(rows)
    groups={}
    for r in rows:
        key=(r['engine'],r['workload'],int(r['concurrency']),r['class'])
        groups.setdefault(key,[]).append(r)
    cells=[]
    for (engine,workload,concurrency,cls),rs in sorted(groups.items()):
        cell=dict(engine=engine,workload=workload,concurrency=concurrency,**{'class':cls},repetitions=len(rs))
        for k in ['started','successful_in_window','late_success','failed','late_failed','timed_out_or_canceled']:
            cell[k]=sum(int(r[k]) for r in rs)
        for k in ['successful_ops_per_sec','p50_ms','p95_ms','p99_ms']:
            v=[float(r[k]) for r in rs]
            cell[k+'_median']=statistics.median(v); cell[k+'_min']=min(v); cell[k+'_max']=max(v)
        cells.append(cell)
    out=Path(a.out); out.parent.mkdir(parents=True,exist_ok=True)
    with out.open('w',newline='') as f:
        w=csv.DictWriter(f,fieldnames=list(cells[0])); w.writeheader(); w.writerows(cells)

if __name__=='__main__': main()
