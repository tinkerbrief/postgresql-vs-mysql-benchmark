#!/usr/bin/env python3
"""Render accessible Markdown tables from the verified cell table."""
import argparse,csv
from pathlib import Path
LABEL={'point':'Point read','join':'Join','order':'Order','mixed':'Mixed'}
def main():
    p=argparse.ArgumentParser(); p.add_argument('--cells',default='results/cells.csv'); p.add_argument('--out',required=True)
    a=p.parse_args()
    with open(a.cells,newline='') as f:
        rows={(r['engine'],r['workload'],int(r['concurrency']),r['class']):r for r in csv.DictReader(f)}
    def value(r,k,precision):
        vals=[float(r[k+'_'+v]) for v in ('median','min','max')]
        fmt=lambda x:f'{x:,.{precision}f}'
        return f'{fmt(vals[0])} ({fmt(vals[1])}–{fmt(vals[2])})'
    out=['### Successful throughput','',
         'Operations per second, median of three runs (minimum–maximum). An order operation is one committed transaction.','',
         '| Workload | Clients | PostgreSQL | MySQL |','|---|---:|---:|---:|']
    for w in LABEL:
        for c in (1,8,32):
            vals=[value(rows[(e,w,c,'total')],'successful_ops_per_sec',0) for e in ('postgres','mysql')]
            out.append(f'| {LABEL[w]} | {c} | {vals[0]} | {vals[1]} |')
    out+=['','### Tail latency','',
          'Milliseconds, median of each run’s p95 (minimum–maximum of the three p95 values).','',
          '| Workload | Clients | PostgreSQL | MySQL |','|---|---:|---:|---:|']
    for w in LABEL:
        for c in (1,8,32):
            vals=[value(rows[(e,w,c,'total')],'p95_ms',3) for e in ('postgres','mysql')]
            out.append(f'| {LABEL[w]} | {c} | {vals[0]} | {vals[1]} |')
    out+=['','### Mixed workload by operation','',
          'Each value is the median of three run-level values. Reads and committed orders are counted separately.','',
          '| Engine | Clients | Reads/s | Orders/s | Read p95 ms | Order p95 ms |','|---|---:|---:|---:|---:|---:|']
    for e,name in [('postgres','PostgreSQL'),('mysql','MySQL')]:
        for c in (1,8,32):
            r=rows[(e,'mixed',c,'point_read')]; w=rows[(e,'mixed',c,'durable_order_transaction')]
            v=[float(r['successful_ops_per_sec_median']),float(w['successful_ops_per_sec_median']),
               float(r['p95_ms_median']),float(w['p95_ms_median'])]
            out.append(f'| {name} | {c} | {v[0]:,.0f} | {v[1]:,.0f} | {v[2]:.3f} | {v[3]:.3f} |')
    Path(a.out).write_text('\n'.join(out)+'\n')
if __name__=='__main__': main()
