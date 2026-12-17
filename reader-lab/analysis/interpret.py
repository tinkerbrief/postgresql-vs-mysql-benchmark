#!/usr/bin/env python3
"""Produce review facts from the checked matrix; no winner selection."""
import argparse,csv,json,statistics
from pathlib import Path

def main():
 p=argparse.ArgumentParser(); p.add_argument('--out',default='results/interpretation.json'); a=p.parse_args()
 root=Path('results/full')
 for f in (root/'matrix_validation.json',root/'recomputation.json',Path('results/cell_qa.json')):
  if json.loads(f.read_text()).get('passed') is not True: raise SystemExit('unpassed '+str(f))
 summaries=[json.loads(f.read_text()) for f in root.glob('raw/*_summary.json')]
 if len(summaries)!=72: raise SystemExit('expected 72 runs')
 with open('results/cells.csv',newline='') as f:
  cells={(r['engine'],r['workload'],int(r['concurrency']),r['class']):r for r in csv.DictReader(f)}
 with open('results/resources.csv',newline='') as f: resources=list(csv.DictReader(f))
 counts={k:sum(s['total']['counts'][k] for s in summaries) for k in
         ('started','successful_in_window','late_success','failed','late_failed','timed_out_or_canceled','latency_samples')}
 pairs=[]
 for w in ('point','join','order','mixed'):
  for c in (1,8,32):
   p=cells['postgres',w,c,'total']; m=cells['mysql',w,c,'total']
   d={'workload':w,'concurrency':c}
   for k in ('successful_ops_per_sec','p95_ms','p99_ms'):
    medp=float(p[k+'_median']); medm=float(m[k+'_median'])
    d[k]={'postgres':medp,'mysql':medm,'postgres_over_mysql':medp/medm if medm else None,
     'ranges_overlap':max(float(p[k+'_min']),float(m[k+'_min']))<=min(float(p[k+'_max']),float(m[k+'_max']))}
   pairs.append(d)
 mixed={}
 for e in ('postgres','mysql'):
  ss=[s for s in summaries if s['engine']==e and s['workload']=='mixed']
  writes=sum(s['total']['counts']['successful_in_window'] for s in ss)
  cls={k:sum(s['classes'].get(k,{}).get('counts',{}).get('successful_in_window',0) for s in ss)
       for k in ('point_read','durable_order_transaction')}
  mixed[e]={'successful':writes,'classes':cls,'write_share':cls['durable_order_transaction']/writes if writes else None}
 def vals(k): return [float(r[k]) for r in resources if r.get(k) not in ('',None)]
 def hi(k): return max(vals(k),default=None)
 def lo(k): return min(vals(k),default=None)
 out={'runs':len(summaries),'counts':counts,'all_write_integrity_passed':all(s['write_integrity']['passed'] for s in summaries),
      'all_shutdown_bounded':all(s['shutdown_bounded'] for s in summaries),
      'resource_extrema':{'minimum_host_available_bytes':lo('host_available_min_bytes'),
       'maximum_client_cpu_cores':hi('client_cpu_cores'),'maximum_database_memory_bytes':hi('db_memory_current_max_bytes'),
       'maximum_database_cpu_percent_of_one_core':hi('db_cpu_percent_of_one_core'),
       'maximum_client_rss_bytes':hi('client_rss_max_bytes'),
       'safety_stops':sum(r['safety_stop_seen']=='True' for r in resources),
       'missing_db_cpu_samples':sum(not r.get('db_cpu_percent_of_one_core') for r in resources)},
      'mixed':mixed,'paired_cells':pairs,
      'note':'Ratios are PostgreSQL divided by MySQL for the same workload and concurrency. Range overlap is descriptive, not a significance test.'}
 Path(a.out).write_text(json.dumps(out,indent=2)+'\n'); print(json.dumps({'runs':out['runs'],'counts':counts,'resources':out['resource_extrema']}))
if __name__=='__main__': main()
