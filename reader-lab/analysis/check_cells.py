#!/usr/bin/env python3
"""Second implementation of the cell aggregation used in figures and article tables."""
import argparse,csv,json,math
from collections import defaultdict
from pathlib import Path

def middle(v):
    v=sorted(v); n=len(v)
    if not n: raise ValueError('empty group')
    return v[n//2] if n%2 else (v[n//2-1]+v[n//2])/2
def same(a,b): return math.isclose(float(a),float(b),rel_tol=1e-11,abs_tol=1e-9)
def main():
    p=argparse.ArgumentParser()
    p.add_argument('--raw',default='results/full/raw'); p.add_argument('--recomputed',default='results/full/recomputed.csv')
    p.add_argument('--cells',default='results/cells.csv'); p.add_argument('--report',default='results/cell_qa.json')
    a=p.parse_args(); groups=defaultdict(list); issues=[]
    for f in Path(a.raw).glob('*_summary.json'):
        s=json.loads(f.read_text()); t=s['total']; l=t['successful_in_window_latency_ms']; c=t['counts']
        groups[(s['engine'],s['workload'],s['concurrency'],'total')].append(
          (s['repetition'],c,t['successful_ops_per_sec'],l['p50_ms'],l['p95_ms'],l['p99_ms']))
    with open(a.recomputed,newline='') as f:
        for r in csv.DictReader(f):
            groups[(r['engine'],r['workload'],int(r['concurrency']),r['class'])].append((
              int(r['repetition']),r,float(r['successful_ops_per_sec']),float(r['p50_ms']),float(r['p95_ms']),float(r['p99_ms'])))
    with open(a.cells,newline='') as f: cells=list(csv.DictReader(f))
    seen=set()
    for row in cells:
        key=(row['engine'],row['workload'],int(row['concurrency']),row['class'])
        if key in seen: issues.append(f'duplicate cell {key}')
        seen.add(key); rs=groups.get(key,[])
        if sorted(r[0] for r in rs)!=[1,2,3]: issues.append(f'repetition coverage {key}')
        if len(rs)!=int(row['repetitions']): issues.append(f'repetition count {key}')
        if not rs: continue
        for index,metric in enumerate(('successful_ops_per_sec','p50_ms','p95_ms','p99_ms'),start=2):
            vals=sorted(float(r[index]) for r in rs)
            for suffix,want in [('median',middle(vals)),('min',vals[0]),('max',vals[-1])]:
                if not same(row[metric+'_'+suffix],want): issues.append(f'{key} {metric}_{suffix}')
        for k in ('started','successful_in_window','late_success','failed','late_failed','timed_out_or_canceled'):
            if int(row[k])!=sum(int(r[1][k]) for r in rs): issues.append(f'{key} {k}')
    if seen!=set(groups): issues.append('missing or extra groups')
    expected={(e,w,c,'total') for e in ('postgres','mysql') for w in ('point','join','order','mixed') for c in (1,8,32)}
    if not expected<=seen: issues.append('missing total cells')
    report={'passed':not issues,'cell_rows':len(cells),'total_cells':sum(k[3]=='total' for k in seen),
            'issues':issues,'method':'Independent aggregation of raw-reconciled run summaries and class CSV; median is over run-level values.'}
    Path(a.report).write_text(json.dumps(report,indent=2)+'\n'); print(json.dumps(report))
    if issues: raise SystemExit(1)
if __name__=='__main__': main()
