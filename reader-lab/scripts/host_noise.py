#!/usr/bin/env python3
"""Supplemental read-only host counters; stop when the full runner exits."""
import argparse,json,time
from pathlib import Path
from datetime import datetime,timezone
p=argparse.ArgumentParser()
p.add_argument('--out',required=True); p.add_argument('--stop-file',required=True); p.add_argument('--interval',type=float,default=5)
a=p.parse_args()
out=Path(a.out); out.parent.mkdir(parents=True,exist_ok=True)
if out.exists(): raise SystemExit('refusing to overwrite host noise log')
def stat():
 v=Path('/proc/stat').read_text().splitlines()[0].split()[1:9]
 return [int(x) for x in v]
def pressure(kind):
 try: return Path('/proc/pressure/'+kind).read_text().strip().splitlines()
 except OSError: return None
def available():
 for line in Path('/proc/meminfo').read_text().splitlines():
  if line.startswith('MemAvailable:'): return int(line.split()[1])*1024
old=stat()
with out.open('w') as f:
 while not Path(a.stop_file).exists():
  time.sleep(a.interval); new=stat(); delta=[b-a for a,b in zip(old,new)]; total=sum(delta); old=new
  row={'timestamp_utc':datetime.now(timezone.utc).isoformat(),'cpu_delta_ticks':delta,
   'cpu_percent':100*(total-delta[3]-delta[4])/total if total else None,
   'iowait_percent':100*delta[4]/total if total else None,'steal_percent':100*delta[7]/total if total else None,
   'loadavg':list(__import__('os').getloadavg()),'mem_available_bytes':available(),
   'pressure':{k:pressure(k) for k in ('cpu','io','memory')}}
  f.write(json.dumps(row,separators=(',',':'))+'\n'); f.flush()
