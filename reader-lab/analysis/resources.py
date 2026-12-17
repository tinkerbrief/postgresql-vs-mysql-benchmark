#!/usr/bin/env python3
"""Summarize sampled metrics inside each measured window; never infer missing samples."""
import argparse,csv,gzip,json,re
from datetime import datetime
from pathlib import Path
def dt(s):
    s=re.sub(r'(\.\d{6})\d+',r'\1',s.replace('Z','+00:00'))
    return datetime.fromisoformat(s).timestamp()
def number(x):
    try: return float(x)
    except (ValueError,TypeError): return None
def main():
    p=argparse.ArgumentParser()
    p.add_argument('--dir',default='results/full'); p.add_argument('--out',default='results/resources.csv')
    a=p.parse_args(); root=Path(a.dir); rows=[]; errors={}
    for sp in sorted((root/'raw').glob('*_summary.json')):
        s=json.loads(sp.read_text()); stem=sp.name.removesuffix('_summary.json')
        start=dt(s['started_at_utc']); end=dt(s['stopped_at_utc'])
        cg=root/'metrics'/(stem+'_database_cgroup.csv'); hp=root/'metrics'/(stem+'_host.jsonl')
        with cg.open(newline='') as f: db=[r for r in csv.DictReader(f) if start<=float(r['sampler_ts_unix'])<=end]
        host=[json.loads(line) for line in hp.read_text().splitlines() if line.strip()]
        host=[r for r in host if start<=dt(r['timestamp_utc'])<=end]
        def delta(items,key):
            if len(items)<2: return None
            x,y=number(items[0].get(key)),number(items[-1].get(key))
            return y-x if x is not None and y is not None and y>=x else None
        def extrema(items,key,fn):
            vals=[number(x.get(key)) for x in items]; vals=[x for x in vals if x is not None]
            return fn(vals) if vals else None
        secs=delta(db,'sampler_ts_unix'); cpu=delta(db,'cpu_usage_usec')
        host_span=dt(host[-1]['timestamp_utc'])-dt(host[0]['timestamp_utc']) if len(host)>1 else None
        client_cpu=delta(host,'process_cpu_seconds')
        row={'engine':s['engine'],'workload':s['workload'],'concurrency':s['concurrency'],'repetition':s['repetition'],
             'run_id':s['run_id'],'db_samples':len(db),'host_samples':len(host),'db_sample_span_s':secs,
             'db_cpu_percent_of_one_core':cpu/1e6/secs*100 if cpu is not None and secs else None,
             'db_memory_current_max_bytes':extrema(db,'memory_current_bytes',max),
             'db_memory_peak_counter_max_bytes':extrema(db,'memory_peak_bytes',max),
             'db_throttled_periods_delta':delta(db,'nr_throttled'),'db_throttled_usec_delta':delta(db,'throttled_usec'),
             'db_read_bytes_delta':delta(db,'io_rbytes'),'db_write_bytes_delta':delta(db,'io_wbytes'),
             'host_available_min_bytes':extrema(host,'memavailable_bytes',min),
             'client_rss_max_bytes':extrema(host,'process_rss_bytes',max),
             'host_sample_span_s':host_span,'client_cpu_seconds_sample_delta':client_cpu,
             'client_cpu_cores':client_cpu/host_span if client_cpu is not None and host_span else None,
             'host_cpu_percent_max':extrema(host,'host_cpu_percent',max),
             'safety_stop_seen':any(r.get('safety_stop_triggered') for r in host)}
        rows.append(row)
        counts=s['total']['counts']
        if counts['failed']+counts['late_failed']:
            with gzip.open(s['raw_events_gzip'],'rt',newline='') as f:
                for r in csv.DictReader(f):
                    if r['outcome'] in ('failed','late_failed'):
                        k=(s['engine'],s['workload'],s['concurrency'],r['error_class'],r['error'])
                        errors[k]=errors.get(k,0)+1
    if not rows: raise SystemExit('no summaries')
    out=Path(a.out); out.parent.mkdir(parents=True,exist_ok=True)
    with out.open('w',newline='') as f:
        w=csv.DictWriter(f,fieldnames=list(rows[0])); w.writeheader(); w.writerows(rows)
    out.with_suffix('.errors.json').write_text(json.dumps([{'engine':k[0],'workload':k[1],'concurrency':k[2],
      'error_class':k[3],'error':k[4],'count':v} for k,v in sorted(errors.items())],indent=2)+'\n')
if __name__=='__main__': main()
