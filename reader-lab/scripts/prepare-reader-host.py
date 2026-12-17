#!/usr/bin/env python3
"""Check the reader's explicitly confirmed isolated host before creating ART-015 resources."""
import argparse,json,os,socket,subprocess
from pathlib import Path
from datetime import datetime,timezone
p=argparse.ArgumentParser()
p.add_argument('--confirm-isolated-lab',action='store_true')
a=p.parse_args()
if not a.confirm_isolated_lab: raise SystemExit('Confirm this is an authorized isolated lab with --confirm-isolated-lab')
if not {0,1,2,3} <= set(os.sched_getaffinity(0)): raise SystemExit('This preset requires allowed CPUs 0 through 3')
for port in (35432,33306):
    with socket.socket() as s:
        try: s.bind(('127.0.0.1',port))
        except OSError: raise SystemExit(f'Local port {port} is occupied')
for cmd in (['docker','version'],['docker','compose','version']):
    subprocess.run(cmd,check=True,stdout=subprocess.DEVNULL)
existing=subprocess.check_output(['docker','ps','-aq','--filter','name=art015-'],text=True).strip()
vols=subprocess.check_output(['docker','volume','ls','-q','--filter','name=art015_'],text=True).strip()
if existing or vols: raise SystemExit('Existing ART-015 resources found; use a fresh lab or inspect them manually')
subprocess.run(['python3','scripts/resource_gate.py','--path','.','--out','evidence/preflight/reader-resource-gate.json','--stage','reader_preflight','--min-mem-bytes','3221225472'],check=True)
out=Path('evidence/preflight/lab-host.json')
if out.exists(): raise SystemExit('Refusing to replace existing preflight evidence')
out.write_text(json.dumps({'status':'passed','checked_at_utc':datetime.now(timezone.utc).isoformat(),
 'isolated_lab_confirmed':True,'headroom_passed':True,'confirmation':'Operator supplied --confirm-isolated-lab',
 'cpu_sets':{'database':'0-1','client':'2-3'}},indent=2)+'\n')
print('Reader host preflight passed.')
